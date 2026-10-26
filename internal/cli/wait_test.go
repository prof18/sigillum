package cli

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/proof"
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
	// Two polls, then the 3 s settle for albums.
	if len(clock.slept) != 3 || clock.slept[0] != 2*time.Second || clock.slept[2] != 3*time.Second {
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
		if now.Sub(time.Date(2026, 10, 26, 10, 15, 0, 0, time.UTC)) == 3*time.Second {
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

func TestWaitExecBackend(t *testing.T) {
	d, _, repo := waitDeps(t, "backend = \"exec\"\n[exec]\ncommand = [\"/bin/true\"]\n")
	if out, code := runOut(t, d, "wait", "--dir", repo); code != ExitOK || out != "NO_REPLY_CHANNEL\n" {
		t.Fatalf("exit=%d out=%q", code, out)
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
