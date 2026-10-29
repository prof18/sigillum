package capture

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestHelperProcess is the detached child for the recorder tests: it plays
// `sigillum record _run` with a fake platform recorder.
func TestHelperProcess(_ *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	flags := map[string]string{}
	for i := 2; i+1 < len(args); i += 2 { // skip "record _run"
		flags[strings.TrimPrefix(args[i], "--")] = args[i+1]
	}
	var limit time.Duration // no limit: record until stopped
	if flags["seconds"] == "1" {
		limit = time.Second
	}
	out := flags["out"]
	rec := func(_ context.Context, stop <-chan struct{}) error {
		<-stop
		return os.WriteFile(out, []byte("fake mp4"), 0o600)
	}
	validate := func(string) error { return nil }
	if err := Run(context.Background(), rec, nil, out, flags["result"], limit, validate); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func testRecorder(t *testing.T) Recorder {
	t.Helper()
	return Recorder{
		Dir:     filepath.Join(t.TempDir(), "recordings"),
		Exe:     os.Args[0],
		ExeArgs: []string{"-test.run=^TestHelperProcess$", "--"},
		Env:     append(os.Environ(), "GO_WANT_HELPER_PROCESS=1"),
		Now:     time.Now,
	}
}

func outFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "rec.mp4")
}

func TestStartWritesStateAndStopReturnsPath(t *testing.T) {
	r := testRecorder(t)
	out := outFile(t)
	st, err := r.Start(IOS, out, nil, map[string]string{"device": "UDID-1"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(r.Dir, "ios.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved State
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.PID != st.PID || saved.PID == 0 || saved.Out != out || saved.Result != filepath.Join(r.Dir, st.ID+".result") || saved.StartedAt.IsZero() || saved.Meta["device"] != "UDID-1" {
		t.Fatalf("state = %+v", saved)
	}
	got, path, err := r.Stop(IOS, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if path != out || got.Meta["device"] != "UDID-1" {
		t.Fatalf("path = %s meta = %v", path, got.Meta)
	}
	if b, _ := os.ReadFile(out); string(b) != "fake mp4" {
		t.Fatalf("output = %q", b)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "ios.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("state not removed")
	}
	if _, err := os.Stat(st.Result); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("result not removed")
	}
}

func TestSecondStartWhileAliveFails(t *testing.T) {
	r := testRecorder(t)
	if _, err := r.Start(IOS, outFile(t), nil, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _, _ = r.Stop(IOS, 10*time.Second) })
	_, err := r.Start(IOS, outFile(t), nil, nil)
	if err == nil || err.Error() != "recording already running for ios" {
		t.Fatalf("err = %v", err)
	}
}

func TestConcurrentStartsLaunchOne(t *testing.T) {
	r := testRecorder(t)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { _, errs[i] = r.Start(IOS, outFile(t), nil, nil) })
	}
	wg.Wait()
	t.Cleanup(func() { _, _, _ = r.Stop(IOS, 10*time.Second) })
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("errors = %v", errs)
	}
}

func TestCapEndsRecordingAndNextStartIsNew(t *testing.T) {
	r := testRecorder(t)
	old, err := r.Start(IOS, outFile(t), []string{"--seconds", "1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, old.Result, 10*time.Second)
	out := outFile(t)
	if _, err := r.Start(IOS, out, nil, nil); err != nil {
		t.Fatalf("start after cap: %v", err)
	}
	_, path, err := r.Stop(IOS, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if path != out {
		t.Fatalf("path = %s, want the new recording %s", path, out)
	}
}

func TestStaleStateIsReplaced(t *testing.T) {
	r := testRecorder(t)
	dead := exec.CommandContext(t.Context(), "/bin/sh", "-c", "exit 0")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	stale, _ := json.Marshal(State{ID: "old", PID: dead.Process.Pid, Result: filepath.Join(r.Dir, "old.result")})
	if err := os.WriteFile(filepath.Join(r.Dir, "ios.json"), stale, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := r.Start(IOS, outFile(t), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _, _ = r.Stop(IOS, 10*time.Second) })
	if st.ID == "old" {
		t.Fatal("stale state kept")
	}
}

func TestStopWithoutRecording(t *testing.T) {
	r := testRecorder(t)
	if _, _, err := r.Stop(IOS, time.Second); err == nil || err.Error() != "no recording running for ios" {
		t.Fatalf("err = %v", err)
	}
}

func TestStopReportsRecorderError(t *testing.T) {
	r := testRecorder(t)
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	res := filepath.Join(r.Dir, "x.result")
	if err := os.WriteFile(res, []byte("error: simulator gone\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ := json.Marshal(State{ID: "x", PID: 0, Result: res})
	if err := os.WriteFile(filepath.Join(r.Dir, "ios.json"), st, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Stop(IOS, time.Second); err == nil || !strings.Contains(err.Error(), "simulator gone") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunWritesErrorResult(t *testing.T) {
	dir := t.TempDir()
	res := filepath.Join(dir, "r.result")
	rec := func(context.Context, <-chan struct{}) error { return errors.New("boom") }
	if err := Run(t.Context(), rec, nil, filepath.Join(dir, "o.mp4"), res, time.Second, nil); err == nil {
		t.Fatal("no error")
	}
	if b, _ := os.ReadFile(res); string(b) != "error: boom\n" {
		t.Fatalf("result = %q", b)
	}
}

func TestRunWaitsForStartedBeforeReadyAndLimit(t *testing.T) {
	dir := t.TempDir()
	res := filepath.Join(dir, "r.result")
	started := make(chan struct{})
	stopped := make(chan time.Time, 1)
	out := filepath.Join(dir, "o.mp4")
	rec := func(_ context.Context, stop <-chan struct{}) error {
		<-stop
		stopped <- time.Now()
		return os.WriteFile(out, nil, 0o600)
	}
	done := make(chan error, 1)
	go func() { done <- Run(t.Context(), rec, started, out, res, 200*time.Millisecond, nil) }()
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(readyPath(res)); !os.IsNotExist(err) {
		t.Fatal("ready written before the recording started")
	}
	began := time.Now()
	close(started)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// The limit counts from the start of the recording, not from launch.
	if d := (<-stopped).Sub(began); d < 150*time.Millisecond {
		t.Fatalf("stopped %s after start", d)
	}
}

func TestRunReportsFailureBeforeStart(t *testing.T) {
	dir := t.TempDir()
	res := filepath.Join(dir, "r.result")
	rec := func(context.Context, <-chan struct{}) error { return errors.New("no permission") }
	if err := Run(t.Context(), rec, make(chan struct{}), filepath.Join(dir, "o.mp4"), res, time.Second, nil); err == nil {
		t.Fatal("no error")
	}
	if b, _ := os.ReadFile(res); string(b) != "error: no permission\n" {
		t.Fatalf("result = %q", b)
	}
}

func TestIOSRecordingArgv(t *testing.T) {
	var got []string
	p := &fakeProc{done: make(chan struct{})}
	start := func(_ context.Context, name string, args ...string) (Process, error) {
		got = append([]string{name}, args...)
		return p, nil
	}
	stop := make(chan struct{})
	close(stop)
	r := &fakeRunner{fn: func(string, []string) ([]byte, []byte, error) { return []byte("0.1\n"), nil, nil }}
	if err := IOSRecording(start, r, "UDID-1", "/tmp/o.mp4")(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "xcrun simctl io UDID-1 recordVideo --codec=h264 --force /tmp/o.mp4" {
		t.Fatalf("argv = %q", got)
	}
	if p.signals != 1 {
		t.Fatalf("signals = %d", p.signals)
	}
}

// fakeProc exits when it receives a signal.
type fakeProc struct {
	mu      sync.Mutex
	signals int
	done    chan struct{}
}

func (p *fakeProc) Signal(os.Signal) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.signals++
	if p.signals == 1 {
		close(p.done)
	}
	return nil
}

func (p *fakeProc) Wait() error {
	<-p.done
	return nil
}

func waitFor(t *testing.T, path string, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s did not appear", path)
}

func TestPadVideoExtendsShortRecording(t *testing.T) {
	path := filepath.Join(t.TempDir(), "o.mp4")
	if err := os.WriteFile(path, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &fakeRunner{fn: func(name string, args []string) ([]byte, []byte, error) {
		if name == "ffprobe" {
			return []byte("0.066667\n"), nil, nil
		}
		return nil, nil, os.WriteFile(args[len(args)-1], []byte("padded"), 0o600)
	}}
	if err := padVideo(t.Context(), r, path, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	got := r.commands()
	want := "ffmpeg -y -loglevel error -i " + path + " -vf tpad=stop_mode=clone:stop_duration=3.933 -c:v libx264 -pix_fmt yuv420p -movflags +faststart " + path + ".pad.mp4"
	if len(got) != 2 || got[1] != want {
		t.Fatalf("commands = %q", got)
	}
	if b, _ := os.ReadFile(path); string(b) != "padded" {
		t.Fatalf("file = %q", b)
	}
}

func TestPadVideoLeavesFullRecording(t *testing.T) {
	r := &fakeRunner{fn: func(string, []string) ([]byte, []byte, error) { return []byte("3.8\n"), nil, nil }}
	if err := padVideo(t.Context(), r, "/tmp/o.mp4", 4*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := r.commands(); len(got) != 1 {
		t.Fatalf("commands = %q", got)
	}
}
