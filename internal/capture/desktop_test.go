package capture

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func mkApp(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, "Contents", "MacOS"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFindHelperOrder(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	configured := filepath.Join(root, "configured", HelperApp)
	prefix := filepath.Join(root, "cellar")
	exe := filepath.Join(prefix, "bin", "sigillum")
	libexec := filepath.Join(prefix, "libexec", HelperApp)
	apps := filepath.Join(root, "Applications")
	installed := filepath.Join(apps, HelperApp)
	fromEnv := filepath.Join(root, "env", HelperApp)
	cwd := filepath.Join(root, "repo")
	dev := filepath.Join(cwd, "helper", "build", HelperApp)
	if err := os.MkdirAll(filepath.Dir(exe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	// Homebrew runs sigillum through a symlink; libexec is next to the real binary.
	link := filepath.Join(root, "bin", "sigillum")
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{configured, libexec, installed, fromEnv, dev} {
		mkApp(t, p)
	}
	t.Chdir(cwd)
	l := HelperLookup{
		Config:       configured,
		Exe:          link,
		Applications: apps,
		Getenv:       func(k string) string { return map[string]string{EnvHelperApp: fromEnv}[k] },
	}
	for _, want := range []string{configured, libexec, installed, fromEnv, dev} {
		got, err := FindHelper(l)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("FindHelper = %q, want %q", got, want)
		}
		if err := os.RemoveAll(want); err != nil {
			t.Fatal(err)
		}
		if want == configured {
			l.Config = ""
		}
	}
	if _, err := FindHelper(l); err == nil || !strings.Contains(err.Error(), "script/build-helper.sh") {
		t.Fatalf("err = %v", err)
	}
}

func TestFindHelperConfiguredButMissing(t *testing.T) {
	l := HelperLookup{Config: filepath.Join(t.TempDir(), "nope.app"), Getenv: func(string) string { return "" }}
	if _, err := FindHelper(l); err == nil || !strings.Contains(err.Error(), "helper_app") {
		t.Fatalf("err = %v", err)
	}
}

func TestDesktopTargetValidate(t *testing.T) {
	for _, tc := range []struct {
		t    DesktopTarget
		ok   bool
		args string
	}{
		{DesktopTarget{Display: "main"}, true, "--display main"},
		{DesktopTarget{WindowTitle: "My App"}, true, "--window-title My App"},
		{DesktopTarget{BundleID: "com.apple.finder"}, true, "--bundle-id com.apple.finder"},
		{DesktopTarget{}, false, ""},
		{DesktopTarget{Display: "2"}, false, ""},
		{DesktopTarget{Display: "main", BundleID: "com.x"}, false, ""},
	} {
		err := tc.t.Validate()
		if (err == nil) != tc.ok {
			t.Errorf("%+v: err = %v", tc.t, err)
		}
		if tc.ok && strings.Join(tc.t.Args(), " ") != tc.args {
			t.Errorf("%+v: args = %q", tc.t, tc.t.Args())
		}
	}
}

func writePNG(t *testing.T, path string, fill func(x, y int) color.Color) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := range 100 {
		for x := range 100 {
			img.Set(x, y, fill(x, y))
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// helperRunner fakes `open`: it plays the helper by writing the out file and
// the result file that the argv names.
func helperRunner(result string, out func(path string)) *fakeRunner {
	return &fakeRunner{fn: func(_ string, args []string) ([]byte, []byte, error) {
		flag := func(f string) string {
			for i, a := range args {
				if a == f && i+1 < len(args) {
					return args[i+1]
				}
			}
			return ""
		}
		if out != nil {
			out(flag("--out"))
		}
		return nil, nil, os.WriteFile(flag("--result"), []byte(result+"\n"), 0o600)
	}}
}

func TestDesktopScreenshotArgv(t *testing.T) {
	out := filepath.Join(t.TempDir(), "d.png")
	r := helperRunner("ok", func(p string) { writePNG(t, p, func(x, _ int) color.Color { return color.Gray{Y: uint8(x)} }) })
	app := "/opt/SigillumCapture.app"
	if err := DesktopScreenshot(context.Background(), r, app, DesktopTarget{BundleID: "com.apple.finder"}, out); err != nil {
		t.Fatal(err)
	}
	want := "open -W -n -a " + app + " --args screenshot --out " + out + " --result " + out + ".result --bundle-id com.apple.finder"
	if got := r.commands(); len(got) != 1 || got[0] != want {
		t.Fatalf("commands = %q\nwant %q", got, want)
	}
	if _, err := os.Stat(out + ".result"); !os.IsNotExist(err) {
		t.Fatal("result file left behind")
	}
}

func TestDesktopScreenshotHelperError(t *testing.T) {
	out := filepath.Join(t.TempDir(), "d.png")
	r := helperRunner("error: no window matches --bundle-id com.x; there are no on-screen windows", nil)
	err := DesktopScreenshot(context.Background(), r, "/a.app", DesktopTarget{BundleID: "com.x"}, out)
	if err == nil || err.Error() != "desktop capture: no window matches --bundle-id com.x; there are no on-screen windows" {
		t.Fatalf("err = %v", err)
	}
}

func TestDesktopScreenshotNoResult(t *testing.T) {
	old := helperResultWait
	helperResultWait = 50 * time.Millisecond
	t.Cleanup(func() { helperResultWait = old })
	out := filepath.Join(t.TempDir(), "d.png")
	err := DesktopScreenshot(context.Background(), &fakeRunner{}, "/a.app", DesktopTarget{Display: "main"}, out)
	if err == nil || !strings.Contains(err.Error(), "no result") {
		t.Fatalf("err = %v", err)
	}
}

func TestDesktopScreenshotBlackImage(t *testing.T) {
	out := filepath.Join(t.TempDir(), "d.png")
	r := helperRunner("ok", func(p string) { writePNG(t, p, func(int, int) color.Color { return color.RGBA{3, 2, 7, 255} }) })
	err := DesktopScreenshot(context.Background(), r, "/a.app", DesktopTarget{Display: "main"}, out)
	if err == nil || !strings.HasPrefix(err.Error(), "desktop capture returned a black image; the screen is probably locked.") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("black image kept")
	}
}

func TestBlackShare(t *testing.T) {
	dir := t.TempDir()
	black := filepath.Join(dir, "black.png")
	writePNG(t, black, func(int, int) color.Color { return color.Black })
	// A dark UI with a little text is mostly, but not 99 %, black.
	mixed := filepath.Join(dir, "mixed.png")
	writePNG(t, mixed, func(x, y int) color.Color {
		if y < 5 && x < 50 {
			return color.White
		}
		return color.Black
	})
	for path, want := range map[string]bool{black: true, mixed: false} {
		got, err := isBlack(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: black = %v", filepath.Base(path), got)
		}
	}
}

func TestDesktopRecordingStopsHelperWithSIGINT(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "d.mp4")
	var result string
	r := &fakeRunner{fn: func(_ string, args []string) ([]byte, []byte, error) {
		for i, a := range args {
			switch a {
			case "--pid-file":
				if err := os.WriteFile(args[i+1], []byte("4242 started\n"), 0o600); err != nil {
					return nil, nil, err
				}
			case "--result":
				result = args[i+1]
			}
		}
		return nil, nil, nil
	}}
	var signalled int
	old := interruptHelper
	interruptHelper = func(pid int) error {
		signalled = pid
		return os.WriteFile(result, []byte("ok\n"), 0o600)
	}
	t.Cleanup(func() { interruptHelper = old })

	stop := make(chan struct{})
	close(stop)
	rec, started := DesktopRecording(r, "/a.app", DesktopTarget{WindowTitle: "Main Window"}, out, 7)
	if err := rec(context.Background(), stop); err != nil {
		t.Fatal(err)
	}
	if signalled != 4242 {
		t.Fatalf("signalled pid = %d", signalled)
	}
	select {
	case <-started:
	default:
		t.Fatal("started not closed")
	}
	got := r.commands()[0]
	prefix := "open -n -a /a.app --args record --out " + out + " --result "
	if !strings.HasPrefix(got, prefix) || !strings.HasSuffix(got, " --window-title Main Window --seconds "+strconv.Itoa(7)) ||
		!strings.Contains(got, " --pid-file ") {
		t.Fatalf("command = %q", got)
	}
}

func TestDesktopRecordingHelperFailsAtStart(t *testing.T) {
	r := helperRunner("error: The user declined TCCs for application, window, display capture", nil)
	rec, _ := DesktopRecording(r, "/a.app", DesktopTarget{Display: "main"}, filepath.Join(t.TempDir(), "d.mp4"), 30)
	err := rec(context.Background(), make(chan struct{}))
	if err == nil || err.Error() != "desktop recording: The user declined TCCs for application, window, display capture" {
		t.Fatalf("err = %v", err)
	}
}

func TestDesktopRecordingEndsByItself(t *testing.T) {
	// The helper hits its own --seconds limit: it writes its pid, then ok.
	r := &fakeRunner{fn: func(_ string, args []string) ([]byte, []byte, error) {
		for i, a := range args {
			if a == "--pid-file" {
				_ = os.WriteFile(args[i+1], []byte("4242 started\n"), 0o600)
			}
		}
		for i, a := range args {
			if a == "--result" {
				go func() {
					time.Sleep(50 * time.Millisecond)
					_ = os.WriteFile(args[i+1], []byte("ok\n"), 0o600)
				}()
			}
		}
		return nil, nil, nil
	}}
	rec, _ := DesktopRecording(r, "/a.app", DesktopTarget{Display: "main"}, filepath.Join(t.TempDir(), "d.mp4"), 1)
	if err := rec(context.Background(), make(chan struct{})); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopRecordingStartTimeoutKillsHelper(t *testing.T) {
	old, oldKill := helperStartWait, killHelper
	helperStartWait = 100 * time.Millisecond
	var killed int
	killHelper = func(pid int) error { killed = pid; return nil }
	t.Cleanup(func() { helperStartWait, killHelper = old, oldKill })
	// The helper launched and wrote its pid, but never started capturing
	// (for example it sits behind the Screen Recording prompt).
	r := &fakeRunner{fn: func(_ string, args []string) ([]byte, []byte, error) {
		for i, a := range args {
			if a == "--pid-file" {
				return nil, nil, os.WriteFile(args[i+1], []byte("4242\n"), 0o600)
			}
		}
		return nil, nil, nil
	}}
	rec, started := DesktopRecording(r, "/a.app", DesktopTarget{Display: "main"}, filepath.Join(t.TempDir(), "d.mp4"), 30)
	err := rec(context.Background(), make(chan struct{}))
	if err == nil || !strings.Contains(err.Error(), "did not start recording") {
		t.Fatalf("err = %v", err)
	}
	if killed != 4242 {
		t.Fatalf("killed = %d", killed)
	}
	select {
	case <-started:
		t.Fatal("started closed")
	default:
	}
}
