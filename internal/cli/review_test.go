package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAgentSendNeedsAReview(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	shot := capturedPNG(t, d)
	stderr := d.Stderr.(interface{ String() string })

	code := Execute(d, []string{"send", shot, "--summary", "x", "--agent", "claude", "--platforms", "desktop", "--dir", repo})
	if code != ExitUsage || !strings.Contains(stderr.String(), "sigillum review "+shot) {
		t.Fatalf("exit = %d, stderr = %v", code, stderr)
	}
	if len(s.sent) != 0 {
		t.Fatal("sent an unreviewed capture")
	}

	if code := Execute(d, []string{"review", shot}); code != ExitOK {
		t.Fatalf("review exit = %d, stderr = %v", code, stderr)
	}
	out := d.Stdout.(interface{ String() string }).String()
	for _, want := range []string{"open " + shot, "shows what the task asked for", "padding", "do not send"} {
		if !strings.Contains(out, want) {
			t.Errorf("review output lacks %q:\n%s", want, out)
		}
	}
	if code := Execute(d, []string{"send", shot, "--summary", "x", "--agent", "claude", "--platforms", "desktop", "--dir", repo}); code != ExitOK {
		t.Fatalf("send after review exit = %d, stderr = %v", code, stderr)
	}
}

func TestRecaptureNeedsANewReview(t *testing.T) {
	d, _, _ := testDeps(t)
	shot := reviewed(t, d, pngFile(t))
	if !wasReviewed(d.Paths, shot) {
		t.Fatal("not reviewed after review")
	}
	if err := os.WriteFile(shot, []byte("\x89PNG\r\n\x1a\nother capture"), 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(shot, later, later); err != nil {
		t.Fatal(err)
	}
	if wasReviewed(d.Paths, shot) {
		t.Fatal("a new capture at the same path counts as reviewed")
	}
}

func TestManualSendNeedsNoReview(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	if code := Execute(d, []string{"send", pngFile(t), "--summary", "x", "--dir", repo}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
}

// frameRunner fakes ffprobe and ffmpeg frame extraction.
type frameRunner struct{ calls []string }

func (r *frameRunner) Run(_ context.Context, _ []string, _, name string, args ...string) ([]byte, []byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	switch name {
	case "ffprobe":
		return []byte("6.000000\n"), nil, nil
	case "ffmpeg":
		pattern := args[len(args)-1]
		for i := 1; i <= 6; i++ {
			if err := os.WriteFile(strings.Replace(pattern, "%02d", "0"+string(rune('0'+i)), 1), []byte("png"), 0o600); err != nil {
				return nil, nil, err
			}
		}
	}
	return nil, nil, nil
}

func TestReviewRecordingShowsFrames(t *testing.T) {
	d, out, _ := testDeps(t)
	r := &frameRunner{}
	d.Runner = r
	video := filepath.Join(t.TempDir(), "flow.mp4")
	if err := os.WriteFile(video, []byte("mp4"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Execute(d, []string{"review", video}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if n := strings.Count(out.String(), "/frame-0"); n != 6 {
		t.Fatalf("frames listed = %d:\n%s", n, out)
	}
	if !strings.Contains(out.String(), filepath.Join(d.Paths.Captures(), "review", "flow-")) {
		t.Fatalf("frames not under the captures dir:\n%s", out)
	}
	if len(r.calls) != 2 || !strings.Contains(r.calls[1], "fps=1.000000,") {
		t.Fatalf("calls = %v", r.calls)
	}
	if !wasReviewed(d.Paths, video) {
		t.Fatal("recording not marked reviewed")
	}
}

func TestReviewUsage(t *testing.T) {
	d, _, _ := testDeps(t)
	if code := Execute(d, []string{"review"}); code != ExitUsage {
		t.Fatalf("no files: exit = %d", code)
	}
	if code := Execute(d, []string{"review", filepath.Join(t.TempDir(), "missing.png")}); code == ExitOK {
		t.Fatal("missing file reviewed")
	}
	txt := filepath.Join(t.TempDir(), "notes.txt")
	_ = os.WriteFile(txt, []byte("x"), 0o600)
	if code := Execute(d, []string{"review", txt}); code == ExitOK {
		t.Fatal("text file reviewed")
	}
}
