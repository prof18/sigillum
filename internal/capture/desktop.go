package capture

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/prof18/sigillum/internal/execx"
)

// Desktop is the platform name for macOS windows and displays.
const Desktop = "desktop"

// HelperApp is the bundle that holds the Screen Recording permission.
const HelperApp = "SigillumCapture.app"

// EnvHelperApp points at the helper app.
const EnvHelperApp = "SIGILLUM_HELPER_APP"

// HelperLookup holds what FindHelper searches.
type HelperLookup struct {
	Config       string // config helper_app
	Exe          string // the sigillum binary, possibly a symlink
	Applications string // "" means /Applications
	Getenv       func(string) string
}

// FindHelper returns the first helper app of: config helper_app, libexec next
// to the real sigillum binary, /Applications, $SIGILLUM_HELPER_APP and
// helper/build in the working directory.
func FindHelper(l HelperLookup) (string, error) {
	if l.Config != "" {
		if !isDir(l.Config) {
			return "", fmt.Errorf("config helper_app %s does not exist", l.Config)
		}
		return l.Config, nil
	}
	var candidates []string
	if l.Exe != "" {
		if resolved, err := filepath.EvalSymlinks(l.Exe); err == nil {
			candidates = append(candidates, filepath.Join(filepath.Dir(resolved), "..", "libexec", HelperApp))
		}
	}
	apps := l.Applications
	if apps == "" {
		apps = "/Applications"
	}
	candidates = append(candidates, filepath.Join(apps, HelperApp))
	if env := l.Getenv(EnvHelperApp); env != "" {
		candidates = append(candidates, env)
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "helper", "build", HelperApp))
	}
	for _, c := range candidates {
		if isDir(c) {
			return filepath.Clean(c), nil
		}
	}
	return "", fmt.Errorf("%s not found; build it with script/build-helper.sh or set helper_app in the config", HelperApp)
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// DesktopTarget names what the helper captures; exactly one field is set.
type DesktopTarget struct {
	Display     string // only "main"
	WindowTitle string
	BundleID    string
}

// Validate checks that exactly one target is set.
func (t DesktopTarget) Validate() error {
	n := 0
	for _, s := range []string{t.Display, t.WindowTitle, t.BundleID} {
		if s != "" {
			n++
		}
	}
	if n != 1 {
		return errors.New("give exactly one of --display main, --window-title or --bundle-id")
	}
	if t.Display != "" && t.Display != "main" {
		return fmt.Errorf("--display accepts only main, got %q", t.Display)
	}
	return nil
}

// Args are the helper flags for t.
func (t DesktopTarget) Args() []string {
	switch {
	case t.Display != "":
		return []string{"--display", t.Display}
	case t.WindowTitle != "":
		return []string{"--window-title", t.WindowTitle}
	default:
		return []string{"--bundle-id", t.BundleID}
	}
}

// helperResultWait bounds the wait for the helper's result once `open` has
// returned; `open -W` sometimes returns before a fast helper has exited.
var helperResultWait = 15 * time.Second

// helperStartWait bounds how long a recording may take to start; the first
// run can sit behind the Screen Recording prompt.
var helperStartWait = 60 * time.Second

// DesktopScreenshot captures t with the helper app into the PNG out.
func DesktopScreenshot(ctx context.Context, r execx.Runner, app string, t DesktopTarget, out string) error {
	result := out + ".result"
	_ = os.Remove(result)
	defer func() { _ = os.Remove(result) }()
	args := append([]string{"-W", "-n", "-a", app, "--args", "screenshot", "--out", out, "--result", result}, t.Args()...)
	if _, stderr, err := r.Run(ctx, nil, "", "open", args...); err != nil {
		return toolError("open", err, stderr)
	}
	line, err := waitHelper(result, helperResultWait, nil)
	if err != nil {
		return err
	}
	if msg, ok := strings.CutPrefix(line, "error: "); ok {
		return fmt.Errorf("desktop capture: %s", msg)
	}
	if err := checkPNG(out); err != nil {
		return err
	}
	black, err := isBlack(out)
	if err != nil {
		return err
	}
	if black {
		_ = os.Remove(out)
		return errors.New("desktop capture returned a black image; the screen is probably locked. Unlock the session or render the UI offscreen")
	}
	return nil
}

// waitHelper polls path for the helper's result line. ready, when not nil,
// ends the wait early with ("", nil).
func waitHelper(path string, wait time.Duration, ready func() bool) (string, error) {
	deadline := time.Now().Add(wait)
	for {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			return strings.TrimSpace(string(data)), nil
		}
		if ready != nil && ready() {
			return "", nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("%s gave no result within %s", HelperApp, wait)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// isBlack reports whether at least 99 % of the pixels of the PNG at path
// have every RGB channel below 8, which is what a locked screen captures.
func isBlack(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		return false, fmt.Errorf("decode %s: %w", path, err)
	}
	b := img.Bounds()
	total := b.Dx() * b.Dy()
	if total == 0 {
		return false, nil
	}
	dark := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if isDark(img, x, y) {
				dark++
			}
		}
	}
	return dark*100 >= total*99, nil
}

func isDark(img image.Image, x, y int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return r>>8 < 8 && g>>8 < 8 && b>>8 < 8
}

// interruptHelper asks the helper to finish its recording.
var interruptHelper = func(pid int) error { return syscall.Kill(pid, syscall.SIGINT) }

// killHelper ends a helper that never started recording.
var killHelper = func(pid int) error { return syscall.Kill(pid, syscall.SIGKILL) }

// DesktopRecording records t with the helper app into the mp4 out, and closes
// the returned channel once the helper captures. `open` returns once the
// helper runs; the helper writes "<pid>" to the pid file at launch and
// "<pid> started" once capturing, takes SIGINT as stop, and writes its result
// when the file is done.
func DesktopRecording(r execx.Runner, app string, t DesktopTarget, out string, seconds int) (Recording, <-chan struct{}) {
	started := make(chan struct{})
	return func(ctx context.Context, stop <-chan struct{}) error {
		result, pidFile := out+".result", out+".pid"
		for _, p := range []string{result, pidFile} {
			_ = os.Remove(p)
			defer func() { _ = os.Remove(p) }()
		}
		args := append([]string{"-n", "-a", app, "--args", "record", "--out", out, "--result", result, "--pid-file", pidFile},
			append(t.Args(), "--seconds", strconv.Itoa(ClampSeconds(seconds)))...)
		if _, stderr, err := r.Run(ctx, nil, "", "open", args...); err != nil {
			return toolError("open", err, stderr)
		}
		pid, capturing := 0, false
		readPID := func() bool {
			data, err := os.ReadFile(pidFile)
			if err != nil {
				return false
			}
			fields := strings.Fields(string(data))
			if len(fields) > 0 {
				pid, _ = strconv.Atoi(fields[0])
			}
			capturing = pid > 0 && len(fields) == 2 && fields[1] == "started"
			return capturing
		}
		line, err := waitHelper(result, helperStartWait, readPID)
		if err != nil {
			readPID()
			if pid > 0 {
				_ = killHelper(pid)
			}
			return fmt.Errorf("%s did not start recording within %s", HelperApp, helperStartWait)
		}
		if line == "" {
			close(started)
			// Recording: wait for stop, or for the helper to end by itself.
			quit := make(chan struct{})
			select {
			case <-stop:
				close(quit)
				if err := interruptHelper(pid); err != nil && !errors.Is(err, syscall.ESRCH) {
					return fmt.Errorf("interrupt %s: %w", HelperApp, err)
				}
			case <-helperDone(result, quit):
			}
			if line, err = waitHelper(result, finishTimeout, nil); err != nil {
				return err
			}
		}
		if msg, ok := strings.CutPrefix(line, "error: "); ok {
			return fmt.Errorf("desktop recording: %s", msg)
		}
		return nil
	}, started
}

// helperDone closes its channel once result exists. Closing quit ends the polling.
func helperDone(result string, quit <-chan struct{}) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if data, err := os.ReadFile(result); err == nil && len(data) > 0 {
				return
			}
			select {
			case <-quit:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	return done
}
