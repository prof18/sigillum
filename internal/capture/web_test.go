package capture

import (
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/prof18/sigillum/internal/execx"
)

func TestViewportPresets(t *testing.T) {
	if got := ResolveViewport(1280, 800, false); got != (Viewport{Width: 1280, Height: 800, Scale: 1}) {
		t.Fatalf("desktop = %+v", got)
	}
	if got := ResolveViewport(1024, 600, false); got.Width != 1024 || got.Height != 600 || got.Mobile {
		t.Fatalf("custom = %+v", got)
	}
	if got := ResolveViewport(1280, 800, true); got != (Viewport{Width: 390, Height: 844, Scale: 3, Mobile: true}) {
		t.Fatalf("mobile = %+v", got)
	}
}

func TestSecondsHasNoUpperLimit(t *testing.T) {
	for in, want := range map[int]int{600: 600, 45: 45, 5: 5, 0: 0, -1: 0} {
		if got := Seconds(in); got != want {
			t.Errorf("Seconds(%d) = %d", in, got)
		}
	}
}

func TestConcatListSingleFrame(t *testing.T) {
	t0 := time.Date(2026, 10, 26, 10, 0, 0, 0, time.UTC)
	got := ConcatList([]Frame{{Name: "f0.jpg", At: t0}}, t0.Add(5*time.Second))
	if want := "file 'f0.jpg'\nduration 5\nfile 'f0.jpg'\n"; got != want {
		t.Fatalf("list = %q, want %q", got, want)
	}
}

func TestConcatListDurationsFromTimestamps(t *testing.T) {
	t0 := time.Date(2026, 10, 26, 10, 0, 0, 0, time.UTC)
	frames := []Frame{{Name: "f0.jpg", At: t0}, {Name: "f1.jpg", At: t0.Add(1500 * time.Millisecond)}}
	got := ConcatList(frames, t0.Add(5*time.Second))
	want := "file 'f0.jpg'\nduration 1.5\nfile 'f1.jpg'\nduration 3.5\nfile 'f1.jpg'\n"
	if got != want {
		t.Fatalf("list = %q, want %q", got, want)
	}
}

func TestEncodeConcatWithFFmpeg(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not on PATH", tool)
		}
	}
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "f0.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, image.NewGray(image.Rect(0, 0, 65, 49)), nil); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	t0 := time.Now()
	list := filepath.Join(dir, "list.txt")
	if err := os.WriteFile(list, []byte(ConcatList([]Frame{{Name: "f0.jpg", At: t0}}, t0.Add(5*time.Second))), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	// The 65×49 frame is cropped to the 61×41 viewport, then rounded to even sizes.
	if err := Encode(t.Context(), execx.OS{}, list, out, 61, 41); err != nil {
		t.Fatal(err)
	}
	probe, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_entries", "stream=width,height:format=duration", "-of", "csv=p=0", out).Output()
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(strings.ReplaceAll(string(probe), "\n", " "))
	if len(fields) != 2 || fields[0] != "60,40" {
		t.Fatalf("probe = %q", probe)
	}
	secs, err := strconv.ParseFloat(fields[1], 64)
	if err != nil || secs < 4.5 || secs > 5.5 {
		t.Fatalf("duration = %q (%v)", probe, err)
	}
}

func chromeInstalled() bool {
	// The same places chromedp's default allocator looks on macOS.
	for _, p := range []string{
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"google-chrome",
	} {
		if _, err := exec.LookPath(p); err == nil {
			return true
		}
	}
	return false
}

func TestWebRealChrome(t *testing.T) {
	if !chromeInstalled() {
		t.Skip("no Chrome found")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hang" {
			<-r.Context().Done() // never finishes loading
			return
		}
		height := 400
		if r.URL.Path == "/tall" {
			height = 20000
		}
		_, _ = fmt.Fprintf(w, `<html><body style="margin:0"><div style="height:%dpx;background:#c33">sigillum</div></body></html>`, height)
	}))
	defer srv.Close()

	check := func(path string, fullPage bool, wantW, wantH int) {
		t.Helper()
		out := filepath.Join(t.TempDir(), "web.png")
		if err := WebScreenshot(t.Context(), srv.URL+path, ResolveViewport(1280, 800, false), fullPage, out); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(out)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		img, err := png.Decode(f)
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != wantW || b.Dy() != wantH {
			t.Fatalf("%s: size = %dx%d, want %dx%d", path, b.Dx(), b.Dy(), wantW, wantH)
		}
	}
	check("/", false, 1280, 800)
	// A page taller than 6× the width is cut at 6× the width.
	check("/tall", true, 1280, 6*1280)

	// Stopping a recording whose page never loads ends it promptly.
	stop := make(chan struct{})
	time.AfterFunc(time.Second, func() { close(stop) })
	began := time.Now()
	err := WebRecording(execx.OS{}, srv.URL+"/hang", ResolveViewport(1280, 800, false), filepath.Join(t.TempDir(), "o.mp4"))(t.Context(), stop)
	if err == nil || time.Since(began) > 10*time.Second {
		t.Fatalf("err = %v after %s", err, time.Since(began))
	}
}
