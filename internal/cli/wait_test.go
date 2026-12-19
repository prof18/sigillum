package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/proof"
	"github.com/prof18/sigillum/internal/transport"
)

// fakeClock drives Now and Sleep; onSleep runs after each advance.
type fakeClock struct {
	now     time.Time
	slept   []time.Duration
	onSleep func(now time.Time)
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) Sleep(_ context.Context, d time.Duration) error {
	c.slept = append(c.slept, d)
	c.now = c.now.Add(d)
	if c.onSleep != nil {
		c.onSleep(c.now)
	}
	return nil
}

func waitDeps(t *testing.T, cfg string) (Deps, *fakeClock, string) {
	t.Helper()
	d := sendDeps(t, cfg, &fakeSender{})
	clock := &fakeClock{now: time.Date(2026, 10, 26, 10, 15, 0, 0, time.UTC)}
	d.Now = clock.Now
	d.Sleep = clock.Sleep
	repo := gitInit(t)
	if err := proof.Save(d.Paths, proof.Record{ID: "20261026T101500Z-a1b2c3", Project: "myapp", RepoRoot: repo, Summary: "new picker", ChatID: "111111111", SentAt: clock.now}); err != nil {
		t.Fatal(err)
	}
	return d, clock, repo
}

func writeEntry(t *testing.T, d Deps, e inbox.Entry) {
	t.Helper()
	if e.ProofID == "" {
		e.ProofID = "20261026T101500Z-a1b2c3"
	}
	if err := inbox.Write(d.Paths, e); err != nil {
		t.Fatal(err)
	}
}

func runOut(t *testing.T, d Deps, args ...string) (string, int) {
	t.Helper()
	var out bytes.Buffer
	d.Stdout = &out
	code := Execute(d, args)
	return out.String(), code
}

func TestWaitApproval(t *testing.T) {
	d, clock, repo := waitDeps(t, hermesConfig)
	calls := 0
	clock.onSleep = func(now time.Time) {
		calls++
		if calls == 2 {
			writeEntry(t, d, inbox.Entry{Text: "Va bene", ReceivedAt: now})
		}
	}
	out, code := runOut(t, d, "wait", "--dir", repo)
	if code != ExitOK || out != "APPROVED\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	// Two polls, then quiet polls until replyQuiet passes with nothing new.
	var total time.Duration
	for _, s := range clock.slept[2:] {
		total += s
	}
	if clock.slept[0] != 2*time.Second || total != replyQuiet {
		t.Fatalf("slept = %v", clock.slept)
	}
	if left, _ := inbox.Unread(d.Paths, "20261026T101500Z-a1b2c3"); len(left) != 0 {
		t.Fatalf("entries not marked read: %+v", left)
	}
}

func TestWaitFeedbackCollectsAlbum(t *testing.T) {
	d, clock, _ := waitDeps(t, hermesConfig)
	writeEntry(t, d, inbox.Entry{Text: "the button is clipped", Media: []string{"/abs/inbox/1-0.jpg"}, ReceivedAt: clock.now})
	clock.onSleep = func(now time.Time) {
		if now.Sub(time.Date(2026, 10, 26, 10, 15, 0, 0, time.UTC)) == 4*time.Second {
			writeEntry(t, d, inbox.Entry{Media: []string{"/abs/inbox/2-0.jpg"}, ReceivedAt: now})
			writeEntry(t, d, inbox.Entry{Reaction: "👎", ReceivedAt: now.Add(time.Nanosecond)})
		}
	}
	out, code := runOut(t, d, "wait", "20261026T101500Z-a1b2c3")
	want := "FEEDBACK\nthe button is clipped\nreaction: 👎\nmedia: /abs/inbox/1-0.jpg\nmedia: /abs/inbox/2-0.jpg\n"
	if code != ExitOK || out != want {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	if left, _ := inbox.Unread(d.Paths, "20261026T101500Z-a1b2c3"); len(left) != 0 {
		t.Fatalf("entries not marked read: %+v", left)
	}
}

func TestWaitTimeout(t *testing.T) {
	d, clock, repo := waitDeps(t, hermesConfig)
	out, code := runOut(t, d, "wait", "--dir", repo, "--timeout", "10s")
	if code != ExitOK || out != "NO_FEEDBACK\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	var total time.Duration
	for _, s := range clock.slept {
		total += s
	}
	if total != 10*time.Second {
		t.Fatalf("slept %v in total", total)
	}
}

func TestWaitTimeoutFromConfig(t *testing.T) {
	d, clock, repo := waitDeps(t, "wait_timeout = \"4s\"\n"+hermesConfig)
	if out, code := runOut(t, d, "wait", "--dir", repo); code != ExitOK || out != "NO_FEEDBACK\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	if len(clock.slept) != 2 {
		t.Fatalf("slept = %v", clock.slept)
	}
}

func TestWaitBackgroundUsesBackgroundTimeout(t *testing.T) {
	d, clock, repo := waitDeps(t, "wait_timeout = \"4s\"\nbackground_wait_timeout = \"6s\"\n"+hermesConfig)
	if out, code := runOut(t, d, "wait", "--dir", repo, "--background"); code != ExitOK || out != "NO_FEEDBACK\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	if len(clock.slept) != 3 {
		t.Fatalf("slept = %v", clock.slept)
	}
}

func TestWaitExecBackend(t *testing.T) {
	d, _, repo := waitDeps(t, "backend = \"exec\"\n[exec]\ncommand = [\"/bin/true\"]\n")
	if out, code := runOut(t, d, "wait", "--dir", repo); code != ExitOK || out != "NO_REPLY_CHANNEL\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
}

func saveLocalProof(t *testing.T, d Deps, repo string, sentAt time.Time) {
	t.Helper()
	if err := proof.Save(d.Paths, proof.Record{ID: "20261026T101500Z-a1b2c3", Project: "myapp", RepoRoot: repo, Summary: "new picker", ChatID: "111111111", SentAt: sentAt, Backend: "local", Files: []string{"/x/a.png"}}); err != nil {
		t.Fatal(err)
	}
}

func TestWaitLocalProof(t *testing.T) {
	d, clock, repo := waitDeps(t, hermesConfig)
	saveLocalProof(t, d, repo, clock.now)
	out, code := runOut(t, d, "wait", "--dir", repo)
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.HasPrefix(out, "SHOW_IN_CHAT\nnew picker\n") || !strings.Contains(out, "\nfile: /x/a.png\n") || !strings.HasSuffix(out, showInChatHint+"\n") {
		t.Fatalf("out = %q", out)
	}
	if len(clock.slept) != 0 {
		t.Fatalf("slept = %v", clock.slept)
	}
}

func TestWaitPlannotatorProof(t *testing.T) {
	// A plannotator proof sent before the config switched back to hermes.
	d, clock, repo := waitDeps(t, hermesConfig)
	if err := proof.Save(d.Paths, proof.Record{ID: "20261026T101500Z-a1b2c3", Project: "myapp", RepoRoot: repo, Summary: "new picker", SentAt: clock.now, Backend: "plannotator", ThreadID: "thr_1"}); err != nil {
		t.Fatal(err)
	}
	out, code := runOut(t, d, "wait", "20261026T101500Z-a1b2c3")
	if code != ExitOK || !strings.HasPrefix(out, "REPLY_IN_INBOX\n") {
		t.Fatalf("exit = %d, out = %q", code, out)
	}
	if len(clock.slept) != 0 {
		t.Fatalf("slept = %v: wait polled for a reply Plannotator delivers", clock.slept)
	}
}

func TestWaitLocalProofIgnoresWaitSettings(t *testing.T) {
	d, clock, repo := waitDeps(t, "wait_timeout = \"soon\"\n"+hermesConfig)
	saveLocalProof(t, d, repo, clock.now)
	out, code := runOut(t, d, "wait", "--dir", repo)
	if code != ExitOK || !strings.HasPrefix(out, "SHOW_IN_CHAT") {
		t.Fatalf("exit = %d, out = %q", code, out)
	}
	if _, err := os.Stat(d.Paths.WaitLock("20261026T101500Z-a1b2c3")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wait lock stat = %v, want not exist", err)
	}
}

func TestWaitNoProof(t *testing.T) {
	d := sendDeps(t, hermesConfig, &fakeSender{})
	if _, code := runOut(t, d, "wait", "--dir", gitInit(t)); code != ExitErr {
		t.Fatalf("exit = %d", code)
	}
	if _, code := runOut(t, d, "wait", "missing-proof"); code != ExitErr {
		t.Fatalf("unknown id exit = %d", code)
	}
}

func TestInboxGroupsAndMarksRead(t *testing.T) {
	d, clock, repo := waitDeps(t, hermesConfig)
	if err := proof.Save(d.Paths, proof.Record{ID: "20261026T091500Z-000001", Project: "myapp", RepoRoot: repo, Summary: "old screen", SentAt: clock.now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := proof.Save(d.Paths, proof.Record{ID: "elsewhere", Project: "other", RepoRoot: "/elsewhere", SentAt: clock.now}); err != nil {
		t.Fatal(err)
	}
	writeEntry(t, d, inbox.Entry{Reaction: "👍", ReceivedAt: clock.now})
	writeEntry(t, d, inbox.Entry{ProofID: "20261026T091500Z-000001", Text: "too dark", Media: []string{"/abs/x.jpg"}, ReceivedAt: clock.now})
	writeEntry(t, d, inbox.Entry{ProofID: "elsewhere", Text: "not this repo", ReceivedAt: clock.now})

	want := "proof 20261026T101500Z-a1b2c3 — new picker\napproved\n" +
		"proof 20261026T091500Z-000001 — old screen\nFEEDBACK\ntoo dark\nmedia: /abs/x.jpg\n"
	out, code := runOut(t, d, "inbox", "--dir", repo, "--peek")
	if code != ExitOK || out != want {
		t.Fatalf("peek exit=%d out=%q", code, out)
	}
	if out, _ := runOut(t, d, "inbox", "--dir", repo); out != want {
		t.Fatalf("second read = %q", out)
	}
	if out, code := runOut(t, d, "inbox", "--dir", repo); code != ExitOK || out != "no unread feedback\n" {
		t.Fatalf("after read exit=%d out=%q", code, out)
	}
	if left, _ := inbox.Unread(d.Paths, "elsewhere"); len(left) != 1 {
		t.Fatalf("other repo touched: %+v", left)
	}
}

func TestPruneRunsBeforeCommands(t *testing.T) {
	d, clock, _ := waitDeps(t, hermesConfig)
	writeEntry(t, d, inbox.Entry{Text: "old", ReceivedAt: clock.now})
	es, _ := inbox.Unread(d.Paths, "20261026T101500Z-a1b2c3")
	if err := inbox.MarkRead(es, clock.now.Add(-800*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, code := runOut(t, d, "version"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if all, _ := inbox.All(d.Paths, "20261026T101500Z-a1b2c3"); len(all) != 0 {
		t.Fatalf("old read entry kept: %+v", all)
	}
}

func TestWaitCollectsLateVoiceNote(t *testing.T) {
	d, clock, _ := waitDeps(t, hermesConfig)
	start := clock.now
	writeEntry(t, d, inbox.Entry{Media: []string{"/abs/inbox/1-0.jpg"}, ReceivedAt: start})
	clock.onSleep = func(now time.Time) {
		if now.Sub(start) == 8*time.Second {
			writeEntry(t, d, inbox.Entry{Text: "[voice] make it bigger", ReceivedAt: now})
		}
	}
	out, code := runOut(t, d, "wait", "20261026T101500Z-a1b2c3")
	want := "FEEDBACK\n[voice] make it bigger\nmedia: /abs/inbox/1-0.jpg\n"
	if code != ExitOK || out != want {
		t.Fatalf("exit=%d out=%q", code, out)
	}
}

func TestWaitHoldsWhileTranscriptionIsPending(t *testing.T) {
	d, clock, _ := waitDeps(t, hermesConfig)
	start := clock.now
	id := "20261026T101500Z-a1b2c3"
	writeEntry(t, d, inbox.Entry{Media: []string{"/abs/inbox/1-0.jpg"}, ReceivedAt: start})
	marker := pendingMarker(t, d, id, start)
	clock.onSleep = func(now time.Time) {
		if now.Sub(start) == 40*time.Second {
			writeEntry(t, d, inbox.Entry{Text: "[voice] slow model", ReceivedAt: now})
			_ = os.Remove(marker)
		}
	}
	out, code := runOut(t, d, "wait", id)
	if code != ExitOK || !strings.Contains(out, "[voice] slow model") {
		t.Fatalf("exit=%d out=%q", code, out)
	}
}

func TestWaitStopsAtCollectCap(t *testing.T) {
	d, clock, _ := waitDeps(t, hermesConfig)
	start := clock.now
	id := "20261026T101500Z-a1b2c3"
	writeEntry(t, d, inbox.Entry{Text: "first", ReceivedAt: start})
	pendingMarker(t, d, id, start)
	out, code := runOut(t, d, "wait", id)
	if code != ExitOK || out != "FEEDBACK\nfirst\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	if waited := clock.now.Sub(start); waited < replyCollectMax || waited > replyCollectMax+waitPoll {
		t.Fatalf("waited %v", waited)
	}
}

// pendingMarker writes a fresh ".pending" marker dated at the fake clock's time.
func pendingMarker(t *testing.T, d Deps, id string, at time.Time) string {
	t.Helper()
	marker := filepath.Join(d.Paths.Inbox(id), "1.pending")
	if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(marker, at, at); err != nil {
		t.Fatal(err)
	}
	return marker
}

func TestWaitExtendsDeadlineForPendingFirstReply(t *testing.T) {
	d, clock, _ := waitDeps(t, hermesConfig)
	start := clock.now
	id := "20261026T101500Z-a1b2c3"
	clock.onSleep = func(now time.Time) {
		if elapsed := now.Sub(start); elapsed == 50*time.Second {
			pendingMarker(t, d, id, now)
		} else if elapsed == 80*time.Second {
			writeEntry(t, d, inbox.Entry{Text: "[voice] only a voice note", ReceivedAt: now})
			_ = os.Remove(filepath.Join(d.Paths.Inbox(id), "1.pending"))
		}
	}
	out, code := runOut(t, d, "wait", id, "--timeout", "1m")
	if code != ExitOK || out != "FEEDBACK\n[voice] only a voice note\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
}

func TestWaitReactsToTheRepliesItReturns(t *testing.T) {
	d, clock, _ := waitDeps(t, hermesConfig)
	s := &fakeSender{}
	d.NewSender = func(config.Config, string) (transport.Sender, error) { return s, nil }
	writeEntry(t, d, inbox.Entry{Text: "the button is clipped", MessageID: "77", ReceivedAt: clock.now})
	if _, code := runOut(t, d, "wait", "20261026T101500Z-a1b2c3"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if strings.Join(s.reactions, ",") != "77 👀" {
		t.Fatalf("reactions = %q", s.reactions)
	}
}

func TestWaitStopsWhenCancelled(t *testing.T) {
	d, clock, _ := waitDeps(t, hermesConfig)
	id := "20261026T101500Z-a1b2c3"
	if err := proof.Save(d.Paths, proof.Record{ID: id, Project: "myapp", MessageIDs: []string{"55"}, SentAt: clock.now}); err != nil {
		t.Fatal(err)
	}
	s := &fakeSender{}
	d.NewSender = func(config.Config, string) (transport.Sender, error) { return s, nil }
	clock.onSleep = func(time.Time) {
		if len(clock.slept) == 2 {
			if out, code := runOut(t, d, "wait", id, "--cancel"); code != ExitOK || out != "CANCELLED\n" {
				t.Errorf("cancel: exit=%d out=%q", code, out)
			}
		}
	}
	out, code := runOut(t, d, "wait", id)
	if code != ExitOK || out != "RESOLVED_IN_CHAT\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	if len(clock.slept) != 2 {
		t.Fatalf("slept = %v", clock.slept)
	}
	if strings.Join(s.reactions, ",") != "55 👌" {
		t.Fatalf("reactions = %q", s.reactions)
	}
	if _, err := os.Stat(d.Paths.WaitCancel(id)); !os.IsNotExist(err) {
		t.Fatalf("cancel marker left: %v", err)
	}
}

func TestWaitCancelWithNoWaitRunning(t *testing.T) {
	d, _, repo := waitDeps(t, hermesConfig)
	if out, code := runOut(t, d, "wait", "--dir", repo, "--cancel"); code != ExitOK || out != "NOT_WAITING\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	if _, err := os.Stat(d.Paths.WaitCancel("20261026T101500Z-a1b2c3")); !os.IsNotExist(err) {
		t.Fatalf("marker written with no wait: %v", err)
	}
}

func TestWaitIgnoresAStaleCancel(t *testing.T) {
	d, _, repo := waitDeps(t, hermesConfig)
	id := "20261026T101500Z-a1b2c3"
	if err := os.MkdirAll(filepath.Dir(d.Paths.WaitCancel(id)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.Paths.WaitCancel(id), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := runOut(t, d, "wait", "--dir", repo, "--timeout", "4s"); code != ExitOK || out != "NO_FEEDBACK\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
}

func TestWaitReportsARepliedProofEvenWhenCancelled(t *testing.T) {
	d, clock, _ := waitDeps(t, hermesConfig)
	id := "20261026T101500Z-a1b2c3"
	clock.onSleep = func(now time.Time) {
		if len(clock.slept) == 1 {
			writeEntry(t, d, inbox.Entry{Text: "the button is clipped", ReceivedAt: now})
			_ = os.WriteFile(d.Paths.WaitCancel(id), nil, 0o600)
		}
	}
	out, code := runOut(t, d, "wait", id)
	if code != ExitOK || out != "FEEDBACK\nthe button is clipped\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
}
