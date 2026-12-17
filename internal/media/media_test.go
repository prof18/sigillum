package media

import (
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type call struct {
	name string
	args []string
}

type fakeRunner struct {
	calls    []call
	duration string
	stream   string
	missing  bool
}

const portraitStream = `{"width":1440,"height":3040}`

func (f *fakeRunner) Run(_ context.Context, _ []string, _, name string, args ...string) ([]byte, []byte, error) {
	f.calls = append(f.calls, call{name, args})
	if f.missing {
		return nil, nil, &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	if name == "ffprobe" {
		stream := f.stream
		if stream == "" {
			stream = portraitStream
		}
		return []byte(`{"streams":[` + stream + `],"format":{"duration":"` + f.duration + `"}}`), nil, nil
	}
	return nil, nil, nil
}

func writePNG(t *testing.T, dir, name string, w, h int) string {
	t.Helper()
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return path
}

func touch(t *testing.T, dir, name string, size int64) string {
	t.Helper()
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	return path
}

func TestPhotoWithinLimits(t *testing.T) {
	dir := t.TempDir()
	files, err := Prepare(t.Context(), &fakeRunner{}, dir, []string{writePNG(t, dir, "a.png", 390, 844)})
	if err != nil {
		t.Fatal(err)
	}
	if files[0].Kind != KindPhoto {
		t.Fatalf("kind = %v", files[0].Kind)
	}
}

func TestPhotoOutsideLimitsBecomesDocument(t *testing.T) {
	dir := t.TempDir()
	tall := writePNG(t, dir, "tall.png", 400, 9000)
	files, err := Prepare(t.Context(), &fakeRunner{}, dir, []string{tall})
	if err != nil {
		t.Fatal(err)
	}
	if files[0].Kind != KindDocument {
		t.Fatalf("tall image kind = %v", files[0].Kind)
	}
}

func TestVideoDuration(t *testing.T) {
	dir := t.TempDir()
	clip := touch(t, dir, "c.mp4", 1000)
	r := &fakeRunner{duration: "12.5"}
	files, err := Prepare(t.Context(), r, dir, []string{clip})
	if err != nil || files[0].Kind != KindVideo {
		t.Fatalf("files = %+v, err = %v", files, err)
	}
	r = &fakeRunner{duration: "600.4"}
	if files, err := Prepare(t.Context(), r, dir, []string{clip}); err != nil || files[0].Kind != KindVideo {
		t.Fatalf("long video: files = %+v, err = %v", files, err)
	}
	r = &fakeRunner{duration: "N/A"}
	if _, err := Prepare(t.Context(), r, dir, []string{clip}); err == nil || !strings.Contains(err.Error(), "cannot read video duration") {
		t.Fatalf("err = %v", err)
	}
}

func TestVideoSizeIsTheDisplayedSize(t *testing.T) {
	dir := t.TempDir()
	clip := touch(t, dir, "c.mp4", 1000)
	cases := map[string]struct {
		stream        string
		width, height int
	}{
		"portrait":         {portraitStream, 1440, 3040},
		"rotated sideways": {`{"width":1920,"height":1080,"side_data_list":[{},{"rotation":-90}]}`, 1080, 1920},
		"upside down":      {`{"width":1920,"height":1080,"side_data_list":[{"rotation":180}]}`, 1920, 1080},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			files, err := Prepare(t.Context(), &fakeRunner{duration: "3", stream: c.stream}, dir, []string{clip})
			if err != nil {
				t.Fatal(err)
			}
			if files[0].Width != c.width || files[0].Height != c.height {
				t.Fatalf("size = %dx%d, want %dx%d", files[0].Width, files[0].Height, c.width, c.height)
			}
		})
	}
	if _, err := Prepare(t.Context(), &fakeRunner{duration: "3", stream: "{}"}, dir, []string{clip}); err == nil || !strings.Contains(err.Error(), "cannot read video size") {
		t.Fatalf("err = %v", err)
	}
}

func TestMovIsConverted(t *testing.T) {
	dir := t.TempDir()
	out := t.TempDir()
	mov := touch(t, dir, "c.mov", 1000)
	r := &fakeRunner{duration: "3"}
	files, err := Prepare(t.Context(), r, out, []string{mov})
	if err != nil {
		t.Fatal(err)
	}
	conv := files[0].Path
	if filepath.Dir(conv) != out || !strings.HasPrefix(filepath.Base(conv), "c-") || filepath.Ext(conv) != ".mp4" {
		t.Fatalf("converted path = %s", conv)
	}
	want := call{"ffmpeg", []string{"-y", "-loglevel", "error", "-i", mov, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", conv}}
	if !reflect.DeepEqual(r.calls[0], want) || files[0].Kind != KindVideo {
		t.Fatalf("calls = %+v files = %+v", r.calls, files)
	}
}

func TestSameBasenameMovsGetDistinctOutputs(t *testing.T) {
	out := t.TempDir()
	a := touch(t, t.TempDir(), "demo.mov", 10)
	b := touch(t, t.TempDir(), "demo.mov", 10)
	files, err := Prepare(t.Context(), &fakeRunner{duration: "2"}, out, []string{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if files[0].Path == files[1].Path {
		t.Fatalf("both conversions write %s", files[0].Path)
	}
}

func TestConvertedVideoSizeIsChecked(t *testing.T) {
	out := t.TempDir()
	mov := touch(t, t.TempDir(), "c.mov", 10)
	r := &bigOutputRunner{}
	if _, err := Prepare(t.Context(), r, out, []string{mov}); err == nil || !strings.Contains(err.Error(), "larger than 50 MB") {
		t.Fatalf("err = %v", err)
	}
}

// bigOutputRunner makes ffmpeg "write" a 51 MB file.
type bigOutputRunner struct{}

func (bigOutputRunner) Run(_ context.Context, _ []string, _, name string, args ...string) ([]byte, []byte, error) {
	if name == "ffmpeg" {
		f, err := os.Create(args[len(args)-1])
		if err != nil {
			return nil, nil, err
		}
		_ = f.Truncate(51 << 20)
		_ = f.Close()
		return nil, nil, nil
	}
	return []byte("2\n"), nil, nil
}

func TestRejected(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		filepath.Join(dir, "missing.png"):      "no such file",
		dir:                                    "not a regular file",
		touch(t, dir, "a.gif", 10):             "unsupported file type",
		touch(t, dir, "big.mp4", 51*1024*1024): "larger than 50 MB",
	}
	for path, want := range cases {
		_, err := Prepare(t.Context(), &fakeRunner{duration: "1"}, dir, []string{path})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", filepath.Base(path), err, want)
		}
	}
}

func TestLargePNGBecomesDocument(t *testing.T) {
	dir := t.TempDir()
	path := writePNG(t, dir, "big.png", 100, 100)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(11 * 1024 * 1024); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	files, err := Prepare(t.Context(), &fakeRunner{}, dir, []string{path})
	if err != nil || files[0].Kind != KindDocument {
		t.Fatalf("files = %+v, err = %v", files, err)
	}
}

func TestMissingFFprobe(t *testing.T) {
	dir := t.TempDir()
	_, err := Prepare(t.Context(), &fakeRunner{missing: true}, dir, []string{touch(t, dir, "c.mp4", 10)})
	if err == nil || !strings.Contains(err.Error(), "brew install ffmpeg") {
		t.Fatalf("err = %v", err)
	}
	var execErr *exec.Error
	if errors.As(err, &execErr) {
		t.Fatal("raw exec error leaked")
	}
}
