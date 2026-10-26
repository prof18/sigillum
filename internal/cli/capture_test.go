package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/prof18/sigillum/internal/capture"
	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/memory"
)

// simRunner fakes xcrun and adb screenshots and runs git for real.
type simRunner struct{ calls []string }

func (r *simRunner) Run(ctx context.Context, env []string, dir, name string, args ...string) ([]byte, []byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	switch name {
	case "xcrun":
		return nil, nil, os.WriteFile(args[len(args)-1], []byte("\x89PNG\r\n\x1a\nimage"), 0o600)
	case "adb":
		return []byte("\x89PNG\r\n\x1a\nimage"), nil, nil
	default:
		return execx.OS{}.Run(ctx, env, dir, name, args...)
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

func TestCaptureIOSWritesFileAndMemory(t *testing.T) {
	repo := gitInit(t)
	t.Chdir(repo)
	d, out, errOut := testDeps(t)
	r := &simRunner{}
	d.Runner = r
	code := Execute(d, []string{"capture", "ios", "--device", "UDID-1", "--launch", "make run-ios", "--app-id", "com.example.app"})
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	path := lastLine(out.String())
	if filepath.Dir(path) != d.Paths.Captures() || !regexp.MustCompile(`^ios-20261026T101500Z-[0-9a-f]{6}\.png$`).MatchString(filepath.Base(path)) {
		t.Fatalf("path = %q", path)
	}
	if r.calls[0] != "xcrun simctl io UDID-1 screenshot --type=png "+path {
		t.Fatalf("calls = %q", r.calls)
	}
	want := "ios: sigillum capture ios --device UDID-1 (launch: make run-ios; app id: com.example.app)"
	if got := memory.Line(d.Paths, repo); got != want {
		t.Fatalf("memory = %q", got)
	}

	out.Reset()
	if code := Execute(d, []string{"capture", "suggest", "--dir", repo}); code != ExitOK {
		t.Fatalf("suggest exit = %d", code)
	}
	if strings.TrimSpace(out.String()) != want {
		t.Fatalf("suggest = %q", out.String())
	}
}

func TestCaptureAndroidWithOut(t *testing.T) {
	t.Chdir(t.TempDir()) // outside a repository: no memory, no error
	d, out, errOut := testDeps(t)
	d.Runner = &simRunner{}
	dest := filepath.Join(t.TempDir(), "a.png")
	if code := Execute(d, []string{"capture", "android", "--device", "SERIAL", "--out", dest}); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if lastLine(out.String()) != dest {
		t.Fatalf("stdout = %q", out.String())
	}
	if _, err := os.Stat(d.Paths.Memory()); !os.IsNotExist(err) {
		t.Fatal("memory written outside a repository")
	}
}

func TestCaptureSuggestNone(t *testing.T) {
	repo := gitInit(t)
	d, out, _ := testDeps(t)
	d.Runner = &simRunner{}
	if code := Execute(d, []string{"capture", "suggest", "--dir", repo}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if strings.TrimSpace(out.String()) != "no capture remembered for this repo" {
		t.Fatalf("stdout = %q", out.String())
	}
}

func TestCaptureUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"capture", "ios"},
		{"capture", "android"},
		{"capture", "web"},
		{"capture", "web", "--url", "http://localhost", "--mobile", "--width", "800"},
		{"record", "start", "ios"},
		{"record", "start", "android"},
		{"record", "start", "web"},
		{"record", "start", "web", "--url", "http://localhost", "--seconds", "x"},
		{"record", "stop"},
		{"record", "stop", "windows"},
		{"record", "_run", "--platform", "ios"},
	} {
		d, _, _ := testDeps(t)
		d.Runner = &simRunner{}
		if code := Execute(d, args); code != ExitUsage {
			t.Errorf("%v: exit = %d", args, code)
		}
	}
}

func TestRecordStopPrintsPathAndRemembers(t *testing.T) {
	repo := gitInit(t)
	d, out, errOut := testDeps(t)
	d.Runner = &simRunner{}
	dir := d.Paths.Recordings()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(t.TempDir(), "rec.mp4")
	result := filepath.Join(dir, "x.result")
	if err := os.WriteFile(result, []byte(video+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, _ := json.Marshal(capture.State{ID: "x", Out: video, Result: result, Meta: map[string]string{
		"command": "sigillum record start ios --device UDID-1", "device": "UDID-1", "dir": repo,
	}})
	if err := os.WriteFile(filepath.Join(dir, "ios.json"), st, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Execute(d, []string{"record", "stop", "ios"}); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, errOut)
	}
	if lastLine(out.String()) != video {
		t.Fatalf("stdout = %q", out.String())
	}
	if got := memory.Line(d.Paths, repo); got != "ios: sigillum record start ios --device UDID-1" {
		t.Fatalf("memory = %q", got)
	}
}

func TestWebCommandLine(t *testing.T) {
	for _, tc := range []struct {
		in   webFlags
		want string
	}{
		{webFlags{url: "http://localhost:3000", width: 1280, height: 800}, "--url http://localhost:3000"},
		{webFlags{url: "http://x/?a=1&b=2", mobile: true, fullPage: true}, "--url 'http://x/?a=1&b=2' --mobile --full-page"},
		{webFlags{url: "http://x", width: 1024, height: 600, seconds: 5}, "--url http://x --width 1024 --height 600 --seconds 5"},
	} {
		if got := tc.in.args(); got != tc.want {
			t.Errorf("args = %q, want %q", got, tc.want)
		}
	}
}

func TestRecordWebRunArgsParse(t *testing.T) {
	for _, w := range []webFlags{
		{url: "http://x", mobile: true, width: defaultWidth, height: defaultHeight, seconds: 45},
		{url: "http://x", width: 1024, height: 600, seconds: 5},
	} {
		args := append([]string{"record", "_run", "--platform", "web", "--out", "o.mp4", "--result", "r"}, w.runArgs()...)
		root := NewRoot(Deps{})
		run, rest, err := root.Find(args)
		if err != nil {
			t.Fatal(err)
		}
		if err := run.ParseFlags(rest); err != nil {
			t.Fatal(err)
		}
		var got webFlags
		got.url, _ = run.Flags().GetString("url")
		got.mobile, _ = run.Flags().GetBool("mobile")
		if err := got.validate(run); err != nil {
			t.Fatalf("%v: %v", w.runArgs(), err)
		}
		if secs, _ := run.Flags().GetInt("seconds"); secs != capture.ClampSeconds(w.seconds) {
			t.Fatalf("seconds = %d", secs)
		}
	}
}
