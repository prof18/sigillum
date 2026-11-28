package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/proof"
	"github.com/prof18/sigillum/internal/session"
	"github.com/prof18/sigillum/internal/transport"
)

// psRunner answers `ps -o ppid=,comm= -p PID` with its parent line.
type psRunner struct{ parent string }

func (r psRunner) Run(_ context.Context, _ []string, _, name string, _ ...string) ([]byte, []byte, error) {
	if name != "ps" {
		return nil, nil, nil
	}
	return []byte(r.parent + "\n"), nil, nil
}

// rewakeDeps has a claude proof of session sess-claude-1 (the id claudeInput
// sends) and an agent, pid 500, that runs until ppid is changed.
func rewakeDeps(t *testing.T) (Deps, *fakeClock, *int, *bytes.Buffer) {
	t.Helper()
	d, clock, _ := waitDeps(t, hermesConfig)
	d.Runner = psRunner{parent: "1 /Applications/claude"}
	ppid := 500
	d.Getppid = func() int { return ppid }
	d.Alive = func(int) bool { return true }
	var errOut bytes.Buffer
	d.Stderr = &errOut
	if err := proof.Save(d.Paths, proof.Record{
		ID: wakeProof, Project: "myapp", RepoRoot: "/repo", Agent: "claude", SessionID: "sess-claude-1",
		Summary: "new picker", SentAt: clock.now,
	}); err != nil {
		t.Fatal(err)
	}
	return d, clock, &ppid, &errOut
}

func rewake(t *testing.T, d Deps, stdin string, args ...string) int {
	t.Helper()
	d.Stdin = strings.NewReader(stdin)
	d.Stdout = &bytes.Buffer{}
	return Execute(d, append([]string{"hook", "rewake"}, args...))
}

func TestRewakeDoesNothingOnTheLocalBackend(t *testing.T) {
	d, clock, _, _ := rewakeDeps(t)
	if err := os.WriteFile(d.Paths.Config, []byte("backend = \"local\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := rewake(t, d, claudeInput("/repo"), "--agent", "claude"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if len(clock.slept) != 0 {
		t.Fatalf("slept = %v", clock.slept)
	}
	if _, err := os.Stat(session.RewakeOwner(d.Paths, "claude", "sess-claude-1")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owner stat = %v, want not exist", err)
	}
}

func TestRewakeWakesTheSessionWithALateReply(t *testing.T) {
	d, clock, _, errOut := rewakeDeps(t)
	s := &fakeSender{}
	d.NewSender = func(config.Config, string) (transport.Sender, error) { return s, nil }
	sleeps := 0
	clock.onSleep = func(now time.Time) {
		sleeps++
		if sleeps == 3 {
			writeEntry(t, d, inbox.Entry{Text: "make it bigger", MessageID: "1940", ReceivedAt: now})
		}
	}

	if code := rewake(t, d, claudeInput("/repo"), "--agent", "claude"); code != ExitRewake {
		t.Fatalf("exit = %d, stderr = %q", code, errOut)
	}
	for _, want := range []string{"sigillum: the user replied", wakeProof, `"new picker"`, "FEEDBACK\nmake it bigger\n", "sigillum wait"} {
		if !strings.Contains(errOut.String(), want) {
			t.Fatalf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	if left, _ := inbox.Unread(d.Paths, wakeProof); len(left) != 0 {
		t.Fatalf("replies not marked read: %+v", left)
	}
	if strings.Join(s.reactions, ",") != "1940 👀" {
		t.Fatalf("reactions = %q", s.reactions)
	}
}

func TestRewakeStopsWhenTheAgentExits(t *testing.T) {
	d, clock, ppid, errOut := rewakeDeps(t)
	clock.onSleep = func(time.Time) { *ppid = 1 }
	if code := rewake(t, d, claudeInput("/repo"), "--agent", "claude"); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %q", code, errOut)
	}
	if errOut.Len() != 0 {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestRewakeWatchesTheAgentBehindAShell(t *testing.T) {
	d, clock, _, _ := rewakeDeps(t)
	d.Runner = psRunner{parent: "77 -zsh"}
	alive := true
	var probed []int
	d.Alive = func(pid int) bool { probed = append(probed, pid); return alive }
	clock.onSleep = func(time.Time) { alive = false }
	if code := rewake(t, d, claudeInput("/repo"), "--agent", "claude"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if len(probed) != 2 || probed[0] != 77 {
		t.Fatalf("probed = %v", probed)
	}
}

func TestRewakeStopsForANewerListener(t *testing.T) {
	d, clock, _, _ := rewakeDeps(t)
	owner := session.RewakeOwner(d.Paths, "claude", "sess-claude-1")
	clock.onSleep = func(time.Time) {
		if err := os.WriteFile(owner, []byte("newer"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if code := rewake(t, d, claudeInput("/repo"), "--agent", "claude"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
}

func TestRewakeLeavesRepliesToARunningWaitAndApprovalsAlone(t *testing.T) {
	d, clock, ppid, errOut := rewakeDeps(t)
	writeEntry(t, d, inbox.Entry{Text: "ok", ReceivedAt: clock.now})
	sleeps := 0
	clock.onSleep = func(time.Time) {
		if sleeps++; sleeps == 5 {
			*ppid = 1
		}
	}
	err := lockfile.With(d.Paths.WaitLock(wakeProof), func() error {
		writeEntry(t, d, inbox.Entry{Text: "fix it", ReceivedAt: clock.now})
		if code := rewake(t, d, claudeInput("/repo"), "--agent", "claude"); code != ExitOK {
			t.Fatalf("exit = %d, stderr = %q", code, errOut)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := inbox.Unread(d.Paths, wakeProof); len(left) != 2 {
		t.Fatalf("unread = %+v", left)
	}
	// Approvals alone never wake the session.
	var feedback []inbox.Entry
	for _, e := range mustUnread(t, d) {
		if e.Text != "ok" {
			feedback = append(feedback, e)
		}
	}
	if err := inbox.MarkRead(feedback, clock.now); err != nil {
		t.Fatal(err)
	}
	*ppid, sleeps = 500, 0
	if code := rewake(t, d, claudeInput("/repo"), "--agent", "claude"); code != ExitOK || sleeps != 5 {
		t.Fatalf("exit = %d sleeps = %d", code, sleeps)
	}
}

func mustUnread(t *testing.T, d Deps) []inbox.Entry {
	t.Helper()
	entries, err := inbox.Unread(d.Paths, wakeProof)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestRewakeIgnoresOtherSessions(t *testing.T) {
	d, clock, ppid, _ := rewakeDeps(t)
	writeEntry(t, d, inbox.Entry{Text: "fix it", ReceivedAt: clock.now})
	clock.onSleep = func(time.Time) { *ppid = 1 }
	for _, args := range [][]string{
		{"--agent", "claude", "--session-id", "other"},
		{"--agent", "pi", "--session-id", "sess-claude-1"},
		{"--agent", "codex"},
		{"--bogus"},
	} {
		if code := rewake(t, d, claudeInput("/repo"), args...); code != ExitOK {
			t.Fatalf("%v: exit = %d", args, code)
		}
	}
	if left, _ := inbox.Unread(d.Paths, wakeProof); len(left) != 1 {
		t.Fatalf("unread = %+v", left)
	}
}

func TestWakeLeavesRepliesToTheOpenSessionsListener(t *testing.T) {
	d, r := wakeDeps(t, hermesConfig, proof.Record{RepoRoot: "/repo", Agent: "claude", SessionID: "sess-1"})
	writeEntry(t, d, inbox.Entry{Text: "fix it", ReceivedAt: d.Now()})
	err := lockfile.With(session.RewakeLock(d.Paths, "claude", "sess-1"), func() error {
		if _, code := runOut(t, d, "wake", wakeProof); code != ExitOK {
			t.Fatalf("exit = %d", code)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("woke while the session listened: %+v", r.calls)
	}
	if left, _ := inbox.Unread(d.Paths, wakeProof); len(left) != 1 {
		t.Fatalf("unread = %+v", left)
	}
}
