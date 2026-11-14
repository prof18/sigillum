package capture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/proof"
)

// Process is a started child process.
type Process interface {
	Signal(os.Signal) error
	Wait() error
}

// StartFunc starts a long-running command, such as a platform recorder.
type StartFunc func(ctx context.Context, name string, args ...string) (Process, error)

// OSStart starts a real process with its output on stderr (the recorder log).
func OSStart(ctx context.Context, name string, args ...string) (Process, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	if err := cmd.Start(); err != nil {
		return nil, toolError(name, err, nil)
	}
	return osProcess{cmd}, nil
}

type osProcess struct{ cmd *exec.Cmd }

func (p osProcess) Signal(s os.Signal) error { return p.cmd.Process.Signal(s) }
func (p osProcess) Wait() error              { return p.cmd.Wait() }

// Recording records until stop is closed, then finishes the output file.
type Recording func(ctx context.Context, stop <-chan struct{}) error

// finishTimeout bounds how long a recorder may take to write its file after SIGINT.
const finishTimeout = 30 * time.Second

// untilStopped runs a recorder process until stop, then interrupts it and
// waits for it to finalise its file.
func untilStopped(ctx context.Context, start StartFunc, stop <-chan struct{}, name string, args ...string) error {
	p, err := start(ctx, name, args...)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- p.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			return fmt.Errorf("%s stopped before the recording ended", name)
		}
		return fmt.Errorf("%s stopped before the recording ended: %w", name, err)
	case <-stop:
	}
	if err := p.Signal(os.Interrupt); err != nil {
		return fmt.Errorf("interrupt %s: %w", name, err)
	}
	select {
	case err := <-done:
		// The exit status after SIGINT varies; the output check decides.
		_ = err
		return nil
	case <-time.After(finishTimeout):
		_ = p.Signal(os.Kill)
		return fmt.Errorf("%s did not finish within %s", name, finishTimeout)
	}
}

// IOSRecording records the whole simulator screen to out. simctl writes a
// frame only when the screen changes, so the last frame is held until stop.
func IOSRecording(start StartFunc, r execx.Runner, udid, out string) Recording {
	return func(ctx context.Context, stop <-chan struct{}) error {
		began := time.Now()
		var stoppedAt time.Time
		stopped := make(chan struct{})
		go func() {
			<-stop
			stoppedAt = time.Now()
			close(stopped)
		}()
		if err := untilStopped(ctx, start, stopped, "xcrun", "simctl", "io", udid, "recordVideo", "--codec=h264", "--force", out); err != nil {
			return err
		}
		return padVideo(ctx, r, out, stoppedAt.Sub(began))
	}
}

// padVideo clones the last frame of path until it lasts want, when it is more
// than half a second short.
func padVideo(ctx context.Context, r execx.Runner, path string, want time.Duration) error {
	stdout, stderr, err := r.Run(ctx, nil, "", "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path)
	if err != nil {
		return toolError("ffprobe", err, stderr)
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(string(stdout)), 64)
	if err != nil {
		return fmt.Errorf("cannot read video duration: %w", err)
	}
	missing := want.Seconds() - secs
	if missing < 0.5 {
		return nil
	}
	tmp := path + ".pad.mp4"
	if _, stderr, err := r.Run(ctx, nil, "", "ffmpeg", "-y", "-loglevel", "error", "-i", path,
		"-vf", fmt.Sprintf("tpad=stop_mode=clone:stop_duration=%.3f", missing),
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", tmp); err != nil {
		_ = os.Remove(tmp)
		return toolError("ffmpeg", err, stderr)
	}
	return os.Rename(tmp, path)
}

// State is RECORDINGS_DIR/<platform>.json for an active recording.
type State struct {
	ID        string            `json:"id"`
	PID       int               `json:"pid"`
	Out       string            `json:"out"`
	Result    string            `json:"result"`
	StartedAt time.Time         `json:"started_at"`
	Meta      map[string]string `json:"meta,omitempty"`
}

// Recorder starts detached `sigillum record _run` processes and stops them.
type Recorder struct {
	Dir string // RECORDINGS_DIR
	Exe string // the sigillum binary
	// ExeArgs go before "record _run"; tests use them to run the test binary.
	ExeArgs []string
	Env     []string // nil inherits the environment
	Now     func() time.Time
}

func (r Recorder) statePath(platform string) string { return filepath.Join(r.Dir, platform+".json") }

// Log is the recorder's output log for platform.
func (r Recorder) Log(platform string) string { return filepath.Join(r.Dir, platform+".log") }

// Start launches a recorder for platform writing to out. runArgs are passed to
// `record _run` after its own flags; meta is kept in the state for Stop's caller.
func (r Recorder) Start(platform, out string, runArgs []string, meta map[string]string) (State, error) {
	var st State
	err := lockfile.With(filepath.Join(r.Dir, platform+".lock"), func() error {
		if cur, err := readState(r.statePath(platform)); err == nil {
			if active(cur) {
				return fmt.Errorf("recording already running for %s", platform)
			}
			// A finished or dead recording nobody stopped is replaced.
			_ = os.Remove(cur.Result)
			_ = os.Remove(readyPath(cur.Result))
		}
		st = State{ID: proof.NewID(r.Now(), nil), Out: out, StartedAt: r.Now().UTC(), Meta: meta}
		st.Result = filepath.Join(r.Dir, st.ID+".result")
		pid, err := r.spawn(platform, append([]string{"--platform", platform, "--out", out, "--result", st.Result}, runArgs...))
		if err != nil {
			return err
		}
		st.PID = pid
		if err := writeJSON(r.statePath(platform), st); err != nil {
			return err
		}
		return waitReady(st, r.Log(platform))
	})
	return st, err
}

// readyTimeout bounds how long Start waits for the recorder to take signals.
// It outlasts helperStartWait, since a desktop recording is ready only once
// the helper app captures.
const readyTimeout = 75 * time.Second

// waitReady returns once the recorder can be stopped with SIGINT, or with its
// error when it ended first.
func waitReady(st State, log string) error {
	deadline := time.Now().Add(readyTimeout)
	for {
		if _, err := os.Stat(readyPath(st.Result)); err == nil {
			return nil
		}
		if data, err := os.ReadFile(st.Result); err == nil {
			if msg, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "error: "); ok {
				return fmt.Errorf("recording failed: %s", msg)
			}
			return nil
		}
		if !alive(st.PID) {
			return fmt.Errorf("the recorder exited at start; see %s", log)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the recorder did not start within %s; see %s", readyTimeout, log)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// readyPath is written by Run once SIGINT no longer kills the recorder.
func readyPath(result string) string { return result + ".ready" }

func (r Recorder) spawn(platform string, runArgs []string) (int, error) {
	logf, err := os.OpenFile(r.Log(platform), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer func() { _ = logf.Close() }()
	args := append(append(append([]string{}, r.ExeArgs...), "record", "_run"), runArgs...)
	// The recorder outlives this process, so it must not inherit a cancelable context.
	cmd := exec.CommandContext(context.Background(), r.Exe, args...)
	cmd.Env = r.Env
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start recorder: %w", err)
	}
	// Reap the child if this process lives on (tests), so its pid reads as dead.
	go func() { _ = cmd.Wait() }()
	return cmd.Process.Pid, nil
}

// Stop interrupts the active recording for platform, waits up to wait for its
// result and returns the state and the output path. The state files are
// removed once a result is read.
func (r Recorder) Stop(platform string, wait time.Duration) (State, string, error) {
	var (
		st   State
		path string
	)
	err := lockfile.With(filepath.Join(r.Dir, platform+".lock"), func() error {
		var err error
		st, err = readState(r.statePath(platform))
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no recording running for %s", platform)
		}
		if err != nil {
			return err
		}
		if alive(st.PID) {
			_ = syscall.Kill(st.PID, syscall.SIGINT)
		}
		result, err := waitResult(st.Result, st.PID, wait)
		if err != nil {
			return fmt.Errorf("%w; see %s", err, r.Log(platform))
		}
		_ = os.Remove(r.statePath(platform))
		_ = os.Remove(st.Result)
		_ = os.Remove(readyPath(st.Result))
		if msg, ok := strings.CutPrefix(result, "error: "); ok {
			return fmt.Errorf("recording failed: %s", msg)
		}
		path = result
		return nil
	})
	return st, path, err
}

func waitResult(path string, pid int, wait time.Duration) (string, error) {
	deadline := time.Now().Add(wait)
	for {
		data, err := os.ReadFile(path)
		if err == nil {
			return strings.TrimSpace(string(data)), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if !alive(pid) {
			// One last look: the result may have been written just before exit.
			if data, err := os.ReadFile(path); err == nil {
				return strings.TrimSpace(string(data)), nil
			}
			return "", errors.New("the recorder exited without a result")
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("the recorder did not finish within %s", wait)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Run is the body of `record _run`: it records until SIGINT, SIGTERM or, when
// limit is positive, limit,
// validates the output and writes the path or "error: …" to result. When
// started is not nil, the recorder counts as ready, and the limit runs, only
// once started is closed; a recording that ends first reports its error.
func Run(ctx context.Context, rec Recording, started <-chan struct{}, out, result string, limit time.Duration, validate func(string) error) error {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- rec(ctx, stop) }()
	var err error
	ended := false
	if started != nil {
		select {
		case <-started:
		case err = <-done:
			ended = true
		}
	}
	if !ended {
		if werr := os.WriteFile(readyPath(result), nil, 0o600); werr != nil {
			close(stop)
			return errors.Join(werr, <-done)
		}
		var expired <-chan time.Time
		if limit > 0 {
			timer := time.NewTimer(limit)
			defer timer.Stop()
			expired = timer.C
		}
		select {
		case <-sigs:
			close(stop)
			err = <-done
		case <-expired:
			close(stop)
			err = <-done
		case err = <-done:
		}
	}
	if err == nil && validate != nil {
		err = validate(out)
	}
	line := out
	if err != nil {
		line = "error: " + err.Error()
	}
	tmp := result + ".tmp"
	if werr := os.WriteFile(tmp, []byte(line+"\n"), 0o600); werr != nil {
		return errors.Join(err, werr)
	}
	return errors.Join(err, os.Rename(tmp, result))
}

// active reports whether st describes a recorder that is still running.
func active(st State) bool {
	if _, err := os.Stat(st.Result); err == nil {
		return false
	}
	return alive(st.PID)
}

func alive(pid int) bool {
	return pid > 0 && syscall.Kill(pid, 0) == nil
}

func readState(path string) (State, error) {
	var st State
	data, err := os.ReadFile(path)
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(data, &st)
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
