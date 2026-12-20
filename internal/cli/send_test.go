package cli

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/media"
	"github.com/prof18/sigillum/internal/proof"
	"github.com/prof18/sigillum/internal/transport"
)

type fakeSender struct {
	mu        sync.Mutex
	topics    atomic.Int32
	sent      [][]media.File
	captions  []string
	threads   []string
	ids       []string
	thread    string
	err       error
	onSend    func()
	reactions []string
}

func (f *fakeSender) React(_ context.Context, messageID, emoji string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reactions = append(f.reactions, messageID+" "+emoji)
	return nil
}

func (f *fakeSender) CreateTopic(context.Context, string) (string, error) {
	n := f.topics.Add(1)
	return fmt.Sprintf("40%d", n), nil
}

func (f *fakeSender) Send(_ context.Context, thread string, files []media.File, caption string) (transport.Result, error) {
	if f.onSend != nil {
		f.onSend()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, files)
	f.captions = append(f.captions, caption)
	f.threads = append(f.threads, thread)
	return transport.Result{MessageIDs: f.ids, ThreadID: f.thread}, f.err
}

func gitInit(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "myapp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	root, _ := filepath.EvalSymlinks(dir)
	return root
}

func pngFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shot.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, image.NewGray(image.Rect(0, 0, 390, 844)))
	_ = f.Close()
	return path
}

const hermesConfig = `backend = "hermes"
allowed_user_ids = [222222222]
[hermes]
chat_id = "111111111"
token_file = "/unused"
`

func sendDeps(t *testing.T, cfg string, s *fakeSender) Deps {
	t.Helper()
	d, _, _ := testDeps(t)
	d.Runner = execx.OS{}
	if cfg != "" {
		if err := os.MkdirAll(filepath.Dir(d.Paths.Config), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(d.Paths.Config, []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	d.NewSender = func(config.Config, string) (transport.Sender, error) { return s, nil }
	return d
}

func TestSendUsage(t *testing.T) {
	s := &fakeSender{}
	d := sendDeps(t, hermesConfig, s)
	shot := pngFile(t)
	many := make([]string, 11)
	for i := range many {
		many[i] = shot
	}
	for _, args := range [][]string{
		{"send", shot},
		{"send", "--summary", "x"},
		append([]string{"send", "--summary", "x"}, many...),
	} {
		if code := Execute(d, args); code != ExitUsage {
			t.Errorf("%v: exit = %d", args[1:3], code)
		}
	}
}

func TestSendSavesProofAndTopic(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"987"}}
	d := sendDeps(t, hermesConfig, s)
	d.Getenv = func(k string) string {
		if k == "PATH" {
			return "/agent/bin:/usr/bin"
		}
		return ""
	}
	out := d.Stdout.(interface{ String() string })
	code := Execute(d, []string{"send", reviewed(t, d, capturedPNG(t, d)), "--summary", "new picker", "--agent", "claude", "--session", "sess-1", "--built-at", "2026-10-26T10:14:00Z", "--platforms", "desktop", "--dir", repo})
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	recs, _ := proof.List(d.Paths)
	if len(recs) != 1 {
		t.Fatalf("proofs = %d", len(recs))
	}
	r := recs[0]
	if r.Project != "myapp" || r.RepoRoot != repo || r.Agent != "claude" || r.SessionID != "sess-1" || r.ThreadID != "401" ||
		r.MessageIDs[0] != "987" || r.Backend != "hermes" || r.ChatID != "111111111" || r.Partial || r.Summary != "new picker" || r.BuiltAt != "2026-10-26T10:14:00Z" || r.Path != "/agent/bin:/usr/bin" {
		t.Fatalf("record = %+v", r)
	}
	if !strings.Contains(out.String(), "sent "+r.ID+" to myapp") {
		t.Fatalf("stdout = %q", out.String())
	}
	if !strings.Contains(s.captions[0], "sigillum "+r.ID) || s.threads[0] != "401" {
		t.Fatalf("caption = %q thread = %q", s.captions[0], s.threads[0])
	}
	cfg, _ := config.Load(d.Paths)
	if cfg.Topics["myapp"] != "401" {
		t.Fatalf("topics = %v", cfg.Topics)
	}
	// The stored topic is reused.
	if code := Execute(d, []string{"send", pngFile(t), "--summary", "again", "--dir", repo}); code != ExitOK {
		t.Fatal("second send failed")
	}
	if s.topics.Load() != 1 || s.threads[1] != "401" {
		t.Fatalf("topics created = %d", s.topics.Load())
	}
}

func TestSendErrorWithoutMessages(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{err: errors.New("boom")}
	d := sendDeps(t, hermesConfig, s)
	if code := Execute(d, []string{"send", pngFile(t), "--summary", "x", "--dir", repo}); code != ExitErr {
		t.Fatalf("exit = %d", code)
	}
	if recs, _ := proof.List(d.Paths); len(recs) != 0 {
		t.Fatal("proof saved after a failed send")
	}
}

func TestSendPartial(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"5"}, err: errors.New("second file failed")}
	d := sendDeps(t, hermesConfig, s)
	if code := Execute(d, []string{"send", pngFile(t), "--summary", "x", "--dir", repo}); code != ExitErr {
		t.Fatalf("exit = %d", code)
	}
	recs, _ := proof.List(d.Paths)
	if len(recs) != 1 || !recs[0].Partial || recs[0].MessageIDs[0] != "5" {
		t.Fatalf("records = %+v", recs)
	}
	if !strings.Contains(d.Stderr.(interface{ String() string }).String(), "sent partially") {
		t.Fatal("no partial message")
	}
}

func TestSendLocalWithoutConfig(t *testing.T) {
	repo := gitInit(t)
	d := sendDeps(t, "", &fakeSender{})
	d.NewSender = nil
	if code := Execute(d, []string{"send", pngFile(t), "--summary", "new picker", "--dir", repo}); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, d.Stderr.(interface{ String() string }).String())
	}
	out := d.Stdout.(interface{ String() string }).String()
	if !strings.HasPrefix(out, "kept ") || !strings.Contains(out, "\n"+ShowInChat+"\nnew picker\n") {
		t.Fatalf("stdout = %q", out)
	}
	found := false
	for _, line := range strings.Split(out, "\n") {
		path, ok := strings.CutPrefix(line, "file: ")
		if ok && filepath.IsAbs(path) && strings.HasSuffix(path, ".png") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no absolute file: line in %q", out)
	}
	recs, err := proof.List(d.Paths)
	if err != nil || len(recs) != 1 {
		t.Fatalf("List = %v, %v", recs, err)
	}
	if recs[0].Backend != config.BackendLocal || recs[0].ThreadID != "" || len(recs[0].MessageIDs) != 0 {
		t.Fatalf("record = %+v", recs[0])
	}
	if _, err := os.Stat(d.Paths.Config); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("config stat = %v, want not exist", err)
	}
}

func TestSendPlannotator(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"msg_1"}, thread: "thr_1"}
	d := sendDeps(t, "backend = \"plannotator\"\n[topics]\nmyapp = \"401\"\n", s)
	shot := reviewed(t, d, capturedPNG(t, d))
	t.Chdir(d.Paths.Captures())
	code := Execute(d, []string{"send", filepath.Base(shot), "--summary", "new picker", "--agent", "claude", "--platforms", "desktop", "--dir", repo})
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	if got := s.sent[0][0].Path; !filepath.IsAbs(got) {
		t.Errorf("sender got %q, want an absolute path", got)
	}
	if s.threads[0] != "" || s.topics.Load() != 0 {
		t.Errorf("thread = %q, topics created = %d: the Inbox has no topics", s.threads[0], s.topics.Load())
	}
	recs, _ := proof.List(d.Paths)
	if len(recs) != 1 {
		t.Fatalf("proofs = %d", len(recs))
	}
	r := recs[0]
	if r.Backend != "plannotator" || r.ThreadID != "thr_1" || !reflect.DeepEqual(r.MessageIDs, []string{"msg_1"}) {
		t.Fatalf("record = %+v", r)
	}
	out := d.Stdout.(interface{ String() string }).String()
	if want := "sent " + r.ID + " to myapp\nREPLY_IN_INBOX\nthread thr_1\n"; !strings.HasSuffix(out, want) {
		t.Fatalf("stdout = %q, want it to end with %q", out, want)
	}
}

// A worker that already has an Inbox thread sends its proof there, not into a new one.
func TestSendPlannotatorReplyTo(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"msg_2"}, thread: "msg_card"}
	d := sendDeps(t, "backend = \"plannotator\"\n", s)
	shot := reviewed(t, d, capturedPNG(t, d))
	code := Execute(d, []string{"send", shot, "--summary", "new picker", "--agent", "claude", "--platforms", "desktop", "--dir", repo, "--reply-to", "msg_card"})
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	if s.threads[0] != "msg_card" {
		t.Fatalf("thread = %q, want the --reply-to thread msg_card", s.threads[0])
	}
}

func TestSendReplyToNeedsPlannotator(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	shot := pngFile(t)
	if code := Execute(d, []string{"send", shot, "--summary", "new picker", "--dir", repo, "--reply-to", "msg_card"}); code != ExitUsage {
		t.Fatalf("exit = %d, want ExitUsage: only the Inbox has threads to reply into", code)
	}
	if len(s.sent) != 0 {
		t.Fatalf("sent %d proofs, want none", len(s.sent))
	}
}

func TestSendMakesRelativePathsAbsolute(t *testing.T) {
	repo := gitInit(t)
	d := sendDeps(t, "", &fakeSender{})
	d.NewSender = nil
	png := pngFile(t)
	t.Chdir(filepath.Dir(png))
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if code := Execute(d, []string{"send", filepath.Base(png), "--summary", "new picker", "--dir", repo}); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %s", code, d.Stderr.(interface{ String() string }).String())
	}
	out := d.Stdout.(interface{ String() string }).String()
	if want := "\nfile: " + wd + "/" + filepath.Base(png) + "\n"; !strings.Contains(out, want) {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
}

func TestConcurrentFirstSendsCreateOneTopic(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	shot := pngFile(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dd := d
			dd.Stdout, dd.Stderr = &strings.Builder{}, &strings.Builder{}
			Execute(dd, []string{"send", shot, "--summary", "x", "--dir", repo})
		}()
	}
	wg.Wait()
	if n := s.topics.Load(); n != 1 {
		t.Fatalf("topics created = %d", n)
	}
}

// capturedPNG writes a screenshot where `sigillum capture` would put it.
// reviewed marks file as shown by `sigillum review`, which agent sends require.
func reviewed(t *testing.T, d Deps, file string) string {
	t.Helper()
	if err := markReviewed(d.Paths, file); err != nil {
		t.Fatal(err)
	}
	return file
}

func capturedPNG(t *testing.T, d Deps) string {
	t.Helper()
	if err := os.MkdirAll(d.Paths.Captures(), 0o700); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(pngFile(t))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(d.Paths.Captures(), "desktop-20261026T101500Z-a1b2c3.png")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAgentSendNeedsARealCapture(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	code := Execute(d, []string{"send", pngFile(t), "--summary", "x", "--agent", "claude", "--platforms", "desktop", "--dir", repo})
	if code != ExitUsage || !strings.Contains(d.Stderr.(interface{ String() string }).String(), "sigillum capture") || !strings.Contains(d.Stderr.(interface{ String() string }).String(), "--external") {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	if len(s.sent) != 0 {
		t.Fatal("sent a file that sigillum did not capture")
	}
	// A manual send can attach anything.
	if code := Execute(d, []string{"send", pngFile(t), "--summary", "x", "--dir", repo}); code != ExitOK {
		t.Fatalf("manual send exit = %d", code)
	}
}

func TestAgentSendOffscreenIsLabelled(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	code := Execute(d, []string{"send", reviewed(t, d, pngFile(t)), "--summary", "RTL layout", "--agent", "codex", "--offscreen", "screen is locked", "--platforms", "android", "--dir", repo})
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	if !strings.HasPrefix(s.captions[0], "[offscreen render: screen is locked] RTL layout") {
		t.Fatalf("caption = %q", s.captions[0])
	}
}

func TestAgentSendExternalIsLabelled(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	code := Execute(d, []string{"send", reviewed(t, d, pngFile(t)), "--summary", "RTL layout", "--agent", "claude", "--external", "atc exec android screenshot", "--platforms", "android", "--dir", repo})
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	if !strings.HasPrefix(s.captions[0], "[captured by atc exec android screenshot] RTL layout") {
		t.Fatalf("caption = %q", s.captions[0])
	}
}

func TestSendExternalAndOffscreenAreExclusive(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	code := Execute(d, []string{"send", pngFile(t), "--summary", "x", "--agent", "codex",
		"--offscreen", "screen is locked", "--external", "adb exec-out screencap", "--dir", repo})
	if code != ExitUsage || !strings.Contains(d.Stderr.(interface{ String() string }).String(), "cannot be used together") {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	if len(s.sent) != 0 {
		t.Fatal("sent despite conflicting flags")
	}
}

func TestAgentSendWithRelativeStateDir(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	if err := os.MkdirAll(d.Paths.State, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(d.Paths.State))
	d.Paths.State = filepath.Base(d.Paths.State)
	shot := capturedPNG(t, d)
	if code := Execute(d, []string{"send", reviewed(t, d, shot), "--summary", "x", "--agent", "pi", "--platforms", "desktop", "--dir", repo}); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
}

func TestSendProjectOverridesTheRepositoryProject(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"987"}}
	d := sendDeps(t, hermesConfig, s)
	out := d.Stdout.(interface{ String() string })
	code := Execute(d, []string{"send", reviewed(t, d, capturedPNG(t, d)), "--summary", "article check", "--agent", "claude",
		"--session", "sess-2", "--platforms", "desktop", "--dir", repo, "--project", "article-checks"})
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	recs, _ := proof.List(d.Paths)
	if len(recs) != 1 || recs[0].Project != "article-checks" || recs[0].RepoRoot != repo || recs[0].SessionID != "sess-2" {
		t.Fatalf("records = %+v", recs)
	}
	if !strings.Contains(out.String(), "to article-checks") {
		t.Fatalf("stdout = %q", out.String())
	}
	cfg, _ := config.Load(d.Paths)
	if cfg.Topics["article-checks"] != "401" || cfg.Topics["myapp"] != "" {
		t.Fatalf("topics = %v", cfg.Topics)
	}
	if !strings.Contains(s.captions[0], "article-checks") {
		t.Fatalf("caption = %q", s.captions[0])
	}
}

// capturedOn writes a screenshot named the way `sigillum capture platform` names it.
func capturedOn(t *testing.T, d Deps, platform, suffix string) string {
	t.Helper()
	src, err := os.ReadFile(capturedPNG(t, d))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(d.Paths.Captures(), platform+"-20261026T101500Z-"+suffix+".png")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAgentSendMustShowEveryDeclaredPlatform(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	ios := capturedOn(t, d, "ios", "aaaaaa")
	android := capturedOn(t, d, "android", "bbbbbb")
	stderr := d.Stderr.(interface{ String() string })

	code := Execute(d, []string{"send", ios, "--summary", "x", "--agent", "claude", "--platforms", "ios,Android, desktop", "--dir", repo})
	if code != ExitUsage || !strings.Contains(stderr.String(), "no capture shows android, desktop") {
		t.Fatalf("exit = %d, stderr = %v", code, stderr)
	}
	if len(s.sent) != 0 {
		t.Fatal("sent proof missing platforms")
	}

	// An external desktop capture is labelled with its platform.
	ext := reviewed(t, d, pngFile(t))
	reviewed(t, d, ios)
	reviewed(t, d, android)
	code = Execute(d, []string{"send", ios, android, "desktop=" + ext, "--summary", "x", "--agent", "claude",
		"--platforms", "ios,android,desktop", "--external", "screencapture", "--dir", repo})
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, stderr)
	}
	if len(s.sent[0]) != 3 {
		t.Fatalf("files sent = %d", len(s.sent[0]))
	}
	recs, _ := proof.List(d.Paths)
	if got := strings.Join(recs[0].Platforms, ","); got != "ios,android,desktop" {
		t.Fatalf("platforms = %q", got)
	}
	if !strings.Contains(s.captions[0], "claude · ios, android, desktop") {
		t.Fatalf("caption = %q", s.captions[0])
	}
}

func TestAgentSendNeedsPlatforms(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	code := Execute(d, []string{"send", capturedPNG(t, d), "--summary", "x", "--agent", "codex", "--dir", repo})
	if code != ExitUsage || !strings.Contains(d.Stderr.(interface{ String() string }).String(), "--platforms is required") {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
}

func TestAgentSendUnknownPlatformNeedsALabel(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	ios := capturedOn(t, d, "ios", "aaaaaa")
	ext := pngFile(t)
	code := Execute(d, []string{"send", ios, ext, "--summary", "x", "--agent", "claude",
		"--platforms", "ios,android", "--external", "adb exec-out screencap", "--dir", repo})
	stderr := d.Stderr.(interface{ String() string }).String()
	if code != ExitUsage || !strings.Contains(stderr, "no capture shows android") || !strings.Contains(stderr, "<platform>=<file>") {
		t.Fatalf("exit = %d, stderr = %v", code, stderr)
	}
}

func TestAgentSendOutPathKeepsItsPlatform(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"1"}}
	d := sendDeps(t, hermesConfig, s)
	out := filepath.Join(t.TempDir(), "shot.png")
	src, _ := os.ReadFile(pngFile(t))
	if err := os.WriteFile(out, src, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := markMade(d.Paths, "android", out); err != nil {
		t.Fatal(err)
	}
	ios := capturedOn(t, d, "ios", "aaaaaa")
	code := Execute(d, []string{"send", reviewed(t, d, ios), reviewed(t, d, out), "--summary", "x", "--agent", "pi", "--platforms", "ios,android", "--dir", repo})
	if code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
}
