package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/capture"
	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/media"
	"github.com/prof18/sigillum/internal/memory"
	"github.com/prof18/sigillum/internal/project"
)

// stopWait bounds how long record stop waits for the recorder's result.
const stopWait = 60 * time.Second

// Default web viewport.
const (
	defaultWidth  = 1280
	defaultHeight = 800
)

// memFlags are stored in capture memory only.
type memFlags struct{ launch, appID string }

func (m *memFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&m.launch, "launch", "", "the command that built and started the app (remembered)")
	cmd.Flags().StringVar(&m.appID, "app-id", "", "bundle id or package name (remembered)")
}

type webFlags struct {
	url              string
	width, height    int64
	mobile, fullPage bool
	seconds          int
}

func (w *webFlags) register(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&w.url, "url", "", "page to capture")
	f.Int64Var(&w.width, "width", defaultWidth, "viewport width")
	f.Int64Var(&w.height, "height", defaultHeight, "viewport height")
	f.BoolVar(&w.mobile, "mobile", false, "390×844 phone viewport at 3x with a mobile user agent")
}

func (w webFlags) validate(cmd *cobra.Command) error {
	if w.url == "" {
		return usageError{errors.New("--url is required")}
	}
	if w.mobile && (cmd.Flags().Changed("width") || cmd.Flags().Changed("height")) {
		return usageError{errors.New("--mobile cannot be combined with --width or --height")}
	}
	return nil
}

// runArgs are the flags record start passes on to record _run.
func (w webFlags) runArgs() []string {
	args := []string{"--url", w.url, "--seconds", strconv.Itoa(capture.ClampSeconds(w.seconds))}
	if w.mobile {
		return append(args, "--mobile")
	}
	return append(args, "--width", strconv.FormatInt(w.width, 10), "--height", strconv.FormatInt(w.height, 10))
}

func (w webFlags) viewport() capture.Viewport {
	return capture.ResolveViewport(w.width, w.height, w.mobile)
}

// args returns the flags as they would be typed, for capture memory.
func (w webFlags) args() string {
	s := "--url " + shellQuote(w.url)
	switch {
	case w.mobile:
		s += " --mobile"
	case w.width != defaultWidth || w.height != defaultHeight:
		s += fmt.Sprintf(" --width %d --height %d", w.width, w.height)
	}
	if w.fullPage {
		s += " --full-page"
	}
	if w.seconds > 0 {
		s += " --seconds " + strconv.Itoa(w.seconds)
	}
	return s
}

type desktopFlags struct {
	target  capture.DesktopTarget
	seconds int
}

func (f *desktopFlags) register(cmd *cobra.Command) {
	fl := cmd.Flags()
	fl.StringVar(&f.target.Display, "display", "", "capture a whole display (only main)")
	fl.StringVar(&f.target.WindowTitle, "window-title", "", "capture the first window whose title contains this text")
	fl.StringVar(&f.target.BundleID, "bundle-id", "", "capture the largest window of this app")
}

func (f desktopFlags) validate() error {
	if err := f.target.Validate(); err != nil {
		return usageError{err}
	}
	return nil
}

// args returns the target as it would be typed, for capture memory.
func (f desktopFlags) args() string {
	a := f.target.Args()
	s := a[0] + " " + shellQuote(a[1])
	if f.seconds > 0 {
		s += " --seconds " + strconv.Itoa(f.seconds)
	}
	return s
}

// runArgs are the flags record start passes on to record _run.
func (f desktopFlags) runArgs(helper string) []string {
	return append(f.target.Args(), "--helper", helper, "--seconds", strconv.Itoa(capture.ClampSeconds(f.seconds)))
}

// helper locates SigillumCapture.app.
func (d Deps) helper() (string, error) {
	cfg, err := config.Load(d.Paths)
	if err != nil {
		return "", err
	}
	exe := d.Exe
	if exe == "" {
		if exe, err = os.Executable(); err != nil {
			return "", err
		}
	}
	getenv := d.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	return capture.FindHelper(capture.HelperLookup{Config: cfg.HelperApp, Exe: exe, Getenv: getenv})
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

func shellQuote(s string) string {
	if shellSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func noArgs(cmd *cobra.Command, args []string) error {
	if err := cobra.NoArgs(cmd, args); err != nil {
		return usageError{err}
	}
	return nil
}

func newCapture(d Deps) *cobra.Command {
	cmd := &cobra.Command{Use: "capture", Short: "Take a screenshot of a simulator, device, web page or macOS window"}
	cmd.AddCommand(newCaptureDevice(d, capture.IOS), newCaptureDevice(d, capture.Android), newCaptureWeb(d),
		newCaptureDesktop(d), newCaptureSuggest(d))
	return cmd
}

func newCaptureDevice(d Deps, platform string) *cobra.Command {
	var device, out string
	var m memFlags
	what := map[string]string{capture.IOS: "simulator UDID", capture.Android: "device serial"}[platform]
	cmd := &cobra.Command{
		Use:   platform,
		Short: "Screenshot the whole " + platform + " screen",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if device == "" {
				return usageError{errors.New("--device is required")}
			}
			return d.shoot(cmd.Context(), platform, out, func(path string) error {
				if platform == capture.IOS {
					return capture.IOSScreenshot(cmd.Context(), d.Runner, device, path)
				}
				return capture.AndroidScreenshot(cmd.Context(), d.Runner, device, path)
			}, memory.Entry{Platform: platform, Command: "sigillum capture " + platform + " --device " + shellQuote(device),
				Device: device, Launch: m.launch, AppID: m.appID})
		},
	}
	cmd.Flags().StringVar(&device, "device", "", what)
	cmd.Flags().StringVar(&out, "out", "", "output PNG (default: a new file in the captures directory)")
	m.register(cmd)
	return cmd
}

func newCaptureWeb(d Deps) *cobra.Command {
	var w webFlags
	var out string
	var m memFlags
	cmd := &cobra.Command{
		Use:   "web",
		Short: "Screenshot a web page in headless Chrome",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := w.validate(cmd); err != nil {
				return err
			}
			return d.shoot(cmd.Context(), capture.Web, out, func(path string) error {
				return capture.WebScreenshot(cmd.Context(), w.url, w.viewport(), w.fullPage, path)
			}, memory.Entry{Platform: capture.Web, Command: "sigillum capture web " + w.args(), URL: w.url, Launch: m.launch, AppID: m.appID})
		},
	}
	w.register(cmd)
	cmd.Flags().BoolVar(&w.fullPage, "full-page", false, "capture the whole page, up to 6 viewport widths tall")
	cmd.Flags().StringVar(&out, "out", "", "output PNG (default: a new file in the captures directory)")
	m.register(cmd)
	return cmd
}

func newCaptureDesktop(d Deps) *cobra.Command {
	var f desktopFlags
	var out string
	var m memFlags
	cmd := &cobra.Command{
		Use:   "desktop",
		Short: "Screenshot a macOS window or the main display through SigillumCapture.app",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := f.validate(); err != nil {
				return err
			}
			app, err := d.helper()
			if err != nil {
				return err
			}
			return d.shoot(cmd.Context(), capture.Desktop, out, func(path string) error {
				return capture.DesktopScreenshot(cmd.Context(), d.Runner, app, f.target, path)
			}, memory.Entry{Platform: capture.Desktop, Command: "sigillum capture desktop " + f.args(), Launch: m.launch, AppID: m.appID})
		},
	}
	f.register(cmd)
	cmd.Flags().StringVar(&out, "out", "", "output PNG (default: a new file in the captures directory)")
	m.register(cmd)
	return cmd
}

// shoot reserves the output, runs take, remembers the capture and prints the path.
func (d Deps) shoot(ctx context.Context, platform, out string, take func(string) error, e memory.Entry) error {
	path, err := capture.Out(out, d.Paths.Captures(), platform, "png", d.Now())
	if err != nil {
		return err
	}
	if err := take(path); err != nil {
		if out == "" {
			_ = os.Remove(path)
		}
		logfile.Event(d.Paths.Log(), d.Now(), "capture-failed", "platform", platform, "error", err.Error())
		return err
	}
	logfile.Event(d.Paths.Log(), d.Now(), "capture", "platform", platform, "out", path)
	if err := markMade(d.Paths, path); err != nil {
		logfile.Event(d.Paths.Log(), d.Now(), "made-failed", "error", err.Error())
	}
	d.remember(ctx, ".", e)
	_, err = fmt.Fprintln(d.Stdout, path)
	return err
}

// remember stores e for the repository containing dir; outside a repository it does nothing.
func (d Deps) remember(ctx context.Context, dir string, e memory.Entry) {
	info, err := project.Resolve(ctx, d.Runner, dir)
	if err != nil {
		return
	}
	if err := memory.Remember(d.Paths, info.MainRoot, e, d.Now()); err != nil {
		logfile.Event(d.Paths.Log(), d.Now(), "memory-failed", "error", err.Error())
	}
}

func newCaptureSuggest(d Deps) *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "suggest",
		Short: "Print the captures that worked before in this repository",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			info, err := project.Resolve(cmd.Context(), d.Runner, dir)
			if err != nil {
				return err
			}
			line := memory.Line(d.Paths, info.MainRoot)
			if line == "" {
				line = "no capture remembered for this repo"
			}
			_, err = fmt.Fprintln(d.Stdout, line)
			return err
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "a directory inside the repository")
	return cmd
}

func newRecord(d Deps) *cobra.Command {
	cmd := &cobra.Command{Use: "record", Short: "Record a short video of a simulator, device, web page or macOS window"}
	start := &cobra.Command{Use: "start", Short: "Start recording in the background"}
	start.AddCommand(newRecordStartDevice(d, capture.IOS), newRecordStartDevice(d, capture.Android), newRecordStartWeb(d),
		newRecordStartDesktop(d))
	cmd.AddCommand(start, newRecordStop(d), newRecordRun(d))
	return cmd
}

func newRecordStartDevice(d Deps, platform string) *cobra.Command {
	var device string
	var m memFlags
	cmd := &cobra.Command{
		Use:   platform,
		Short: "Start recording the whole " + platform + " screen",
		Args:  noArgs,
		RunE: func(*cobra.Command, []string) error {
			if device == "" {
				return usageError{errors.New("--device is required")}
			}
			return d.startRecording(platform, []string{"--device", device}, map[string]string{
				"command": "sigillum record start " + platform + " --device " + shellQuote(device),
				"device":  device, "launch": m.launch, "app_id": m.appID,
			})
		},
	}
	cmd.Flags().StringVar(&device, "device", "", "simulator UDID or device serial")
	m.register(cmd)
	return cmd
}

func newRecordStartWeb(d Deps) *cobra.Command {
	var w webFlags
	var m memFlags
	cmd := &cobra.Command{
		Use:   "web",
		Short: "Start recording a web page in headless Chrome",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := w.validate(cmd); err != nil {
				return err
			}
			secs := capture.ClampSeconds(w.seconds)
			remembered := w
			if !cmd.Flags().Changed("seconds") {
				remembered.seconds = 0
			} else {
				remembered.seconds = secs
			}
			return d.startRecording(capture.Web, w.runArgs(), map[string]string{
				"command": "sigillum record start web " + remembered.args(),
				"url":     w.url, "launch": m.launch, "app_id": m.appID,
			})
		},
	}
	w.register(cmd)
	cmd.Flags().IntVar(&w.seconds, "seconds", capture.MaxVideoSeconds, "stop by itself after this many seconds (at most 30)")
	m.register(cmd)
	return cmd
}

func newRecordStartDesktop(d Deps) *cobra.Command {
	var f desktopFlags
	var m memFlags
	cmd := &cobra.Command{
		Use:   "desktop",
		Short: "Start recording a macOS window or the main display through SigillumCapture.app",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := f.validate(); err != nil {
				return err
			}
			app, err := d.helper()
			if err != nil {
				return err
			}
			remembered := f
			if !cmd.Flags().Changed("seconds") {
				remembered.seconds = 0
			} else {
				remembered.seconds = capture.ClampSeconds(f.seconds)
			}
			return d.startRecording(capture.Desktop, f.runArgs(app), map[string]string{
				"command": "sigillum record start desktop " + remembered.args(),
				"launch":  m.launch, "app_id": m.appID,
			})
		},
	}
	f.register(cmd)
	cmd.Flags().IntVar(&f.seconds, "seconds", capture.MaxVideoSeconds, "stop by itself after this many seconds (at most 30)")
	m.register(cmd)
	return cmd
}

func (d Deps) recorder() (capture.Recorder, error) {
	exe := d.Exe
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return capture.Recorder{}, err
		}
	}
	return capture.Recorder{Dir: d.Paths.Recordings(), Exe: exe, Now: d.Now}, nil
}

func (d Deps) startRecording(platform string, runArgs []string, meta map[string]string) error {
	rec, err := d.recorder()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(rec.Dir, 0o700); err != nil {
		return err
	}
	if meta["dir"], err = os.Getwd(); err != nil {
		return err
	}
	out, err := capture.Out("", d.Paths.Captures(), platform, "mp4", d.Now())
	if err != nil {
		return err
	}
	st, err := rec.Start(platform, out, runArgs, meta)
	if err != nil {
		_ = os.Remove(out)
		return err
	}
	logfile.Event(d.Paths.Log(), d.Now(), "record-start", "platform", platform, "id", st.ID, "out", out)
	_, _ = fmt.Fprintf(d.Stderr, "recording %s; stop with: sigillum record stop %s\n", platform, platform)
	_, err = fmt.Fprintln(d.Stdout, out)
	return err
}

func validPlatform(p string) bool {
	return p == capture.IOS || p == capture.Android || p == capture.Web || p == capture.Desktop
}

func newRecordStop(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "stop PLATFORM",
		Short: "Stop the recording and print the mp4 path",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 || !validPlatform(args[0]) {
				return usageError{errors.New("give one platform: ios, android, web or desktop")}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			platform := args[0]
			st, path, err := capture.Recorder{Dir: d.Paths.Recordings()}.Stop(platform, stopWait)
			if err != nil {
				logfile.Event(d.Paths.Log(), d.Now(), "record-failed", "platform", platform, "error", err.Error())
				return err
			}
			logfile.Event(d.Paths.Log(), d.Now(), "record-stop", "platform", platform, "id", st.ID, "out", path)
			if err := markMade(d.Paths, path); err != nil {
				logfile.Event(d.Paths.Log(), d.Now(), "made-failed", "error", err.Error())
			}
			if dir := st.Meta["dir"]; dir != "" {
				d.remember(cmd.Context(), dir, memory.Entry{Platform: platform, Command: st.Meta["command"],
					Device: st.Meta["device"], URL: st.Meta["url"], Launch: st.Meta["launch"], AppID: st.Meta["app_id"]})
			}
			_, err = fmt.Fprintln(d.Stdout, path)
			return err
		},
	}
}

// newRecordRun is the detached recorder process that record start launches.
func newRecordRun(d Deps) *cobra.Command {
	var platform, out, result, device, helper string
	var w webFlags
	var desk desktopFlags
	cmd := &cobra.Command{
		Use:    "_run",
		Hidden: true,
		Args:   noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			if !validPlatform(platform) || out == "" || result == "" {
				return usageError{errors.New("--platform, --out and --result are required")}
			}
			start := d.Start
			if start == nil {
				start = capture.OSStart
			}
			var rec capture.Recording
			var started <-chan struct{}
			switch platform {
			case capture.IOS, capture.Android:
				if device == "" {
					return usageError{errors.New("--device is required")}
				}
				if platform == capture.IOS {
					rec = capture.IOSRecording(start, d.Runner, device, out)
				} else {
					rec = capture.AndroidRecording(start, d.Runner, device, out)
				}
			case capture.Desktop:
				if err := desk.validate(); err != nil {
					return err
				}
				if helper == "" {
					return usageError{errors.New("--helper is required")}
				}
				rec, started = capture.DesktopRecording(d.Runner, helper, desk.target, out, w.seconds)
			default:
				if err := w.validate(cmd); err != nil {
					return err
				}
				rec = capture.WebRecording(d.Runner, w.url, w.viewport(), out)
			}
			limit := time.Duration(capture.ClampSeconds(w.seconds)) * time.Second
			validate := func(path string) error {
				_, err := media.Prepare(ctx, d.Runner, d.Paths.Captures(), []string{path})
				return err
			}
			return capture.Run(ctx, rec, started, out, result, limit, validate)
		},
	}
	f := cmd.Flags()
	f.StringVar(&platform, "platform", "", "ios, android, web or desktop")
	f.StringVar(&out, "out", "", "output mp4")
	f.StringVar(&result, "result", "", "file that receives the output path or the error")
	f.StringVar(&device, "device", "", "simulator UDID or device serial")
	w.register(cmd)
	desk.register(cmd)
	f.StringVar(&helper, "helper", "", "path to SigillumCapture.app")
	f.IntVar(&w.seconds, "seconds", capture.MaxVideoSeconds, "stop after this many seconds (at most 30)")
	return cmd
}
