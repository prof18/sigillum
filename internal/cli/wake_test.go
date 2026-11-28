package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/proof"
	"github.com/prof18/sigillum/internal/transport"
)

const wakeProof = "20261026T101500Z-a1b2c3"

// wakeRunner records the commands wake runs.
type wakeRunner struct {
	calls []wakeCall
	err   error
	// agents answers `claude agents --json --all`, one answer per call (the last repeats).
	agents []string
}

type wakeCall struct {
	env       []string
	dir, name string
	args      []string
}

func (r *wakeRunner) Run(_ context.Context, env []string, dir, name string, args ...string) ([]byte, []byte, error) {
	r.calls = append(r.calls, wakeCall{env, dir, name, args})
	if len(args) > 0 && args[0] == "agents" {
		if len(r.agents) == 0 {
			return []byte("[]"), nil, nil
		}
		out := r.agents[0]
		if len(r.agents) > 1 {
			r.agents = r.agents[1:]
		}
		return []byte(out), nil, nil
	}
	if len(args) > 0 && args[0] == "stop" {
		return nil, nil, nil
	}
	return []byte("started"), nil, r.err
}

func wakeDeps(t *testing.T, cfg string, rec proof.Record) (Deps, *wakeRunner) {
	t.Helper()
	d, _, _ := waitDeps(t, cfg)
	r := &wakeRunner{}
	d.Runner = r
	rec.ID = wakeProof
	if err := proof.Save(d.Paths, rec); err != nil {
		t.Fatal(err)
	}
	return d, r
}

func TestWakeResumesTheAgentWithTheReplies(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), nil, 0o700); err != nil {
		t.Fatal(err)
	}
	d, r := wakeDeps(t, hermesConfig, proof.Record{
		Project: "myapp", RepoRoot: "/repo", Agent: "claude", SessionID: "sess-1", Summary: "new picker",
		Path: bin + ":/usr/bin",
	})
	writeEntry(t, d, inbox.Entry{Text: "make it bigger", ReceivedAt: d.Now()})
	writeEntry(t, d, inbox.Entry{Text: "and blue", Media: []string{"/x/a.png"}, ReceivedAt: d.Now()})

	if _, code := runOut(t, d, "wake", wakeProof); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	if len(r.calls) != 2 || strings.Join(r.calls[0].args, " ") != "agents --json --all" {
		t.Fatalf("calls = %+v", r.calls)
	}
	c := r.calls[1]
	if c.dir != "/repo" || c.name != filepath.Join(bin, "claude") || strings.Join(c.args[:3], " ") != "--bg --resume sess-1" {
		t.Fatalf("call = %+v", c)
	}
	prompt := c.args[3]
	for _, want := range []string{wakeProof, `"new picker"`, "FEEDBACK\nmake it bigger\nand blue\nmedia: /x/a.png\n", "sigillum wait"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, prompt)
		}
	}
	if c.env[len(c.env)-1] != "PATH="+bin+":/usr/bin" {
		t.Fatalf("env ends with %q", c.env[len(c.env)-1])
	}
	if left, _ := inbox.Unread(d.Paths, wakeProof); len(left) != 0 {
		t.Fatalf("replies not marked read: %+v", left)
	}
	logs, _ := os.ReadDir(d.Paths.WakeLogs())
	if len(logs) != 1 {
		t.Fatalf("wake logs = %v", logs)
	}

	// A second run, as from the second reply of a burst, finds nothing to do.
	if _, code := runOut(t, d, "wake", wakeProof); code != ExitOK || len(r.calls) != 2 {
		t.Fatalf("exit = %d calls = %d", code, len(r.calls))
	}
}

func TestWakeDoesNothingOnTheLocalBackend(t *testing.T) {
	d, r := wakeDeps(t, "backend = \"local\"\n", proof.Record{Project: "myapp", RepoRoot: "/repo", Agent: "claude", SessionID: "sess-1"})
	writeEntry(t, d, inbox.Entry{Text: "make it bigger", ReceivedAt: d.Now()})
	if _, code := runOut(t, d, "wake", wakeProof); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	if len(r.calls) != 0 {
		t.Fatalf("calls = %+v", r.calls)
	}
	if left, _ := inbox.Unread(d.Paths, wakeProof); len(left) != 1 {
		t.Fatalf("unread = %+v", left)
	}
}

func TestWakeLeavesRepliesToARunningWait(t *testing.T) {
	d, r := wakeDeps(t, hermesConfig, proof.Record{RepoRoot: "/repo", Agent: "codex", SessionID: "s"})
	writeEntry(t, d, inbox.Entry{Text: "fix it", ReceivedAt: d.Now()})
	err := lockfile.With(d.Paths.WaitLock(wakeProof), func() error {
		if _, code := runOut(t, d, "wake", wakeProof); code != ExitOK {
			t.Fatalf("exit = %d", code)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("woke while a wait listened: %+v", r.calls)
	}
	if left, _ := inbox.Unread(d.Paths, wakeProof); len(left) != 1 {
		t.Fatalf("unread = %+v", left)
	}
}

func TestWakeSkips(t *testing.T) {
	for _, tt := range []struct {
		name, cfg string
		rec       proof.Record
		entry     inbox.Entry
	}{
		{"approval", hermesConfig, proof.Record{Agent: "claude", SessionID: "s"}, inbox.Entry{Text: "ok"}},
		{"disabled", hermesConfig + "\n[wake]\ndisabled = true\n", proof.Record{Agent: "claude", SessionID: "s"}, inbox.Entry{Text: "fix"}},
		{"no session", hermesConfig, proof.Record{Agent: "claude"}, inbox.Entry{Text: "fix"}},
		{"manual send", hermesConfig, proof.Record{Agent: "manual", SessionID: "s"}, inbox.Entry{Text: "fix"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, r := wakeDeps(t, tt.cfg, tt.rec)
			tt.entry.ReceivedAt = d.Now()
			writeEntry(t, d, tt.entry)
			if _, code := runOut(t, d, "wake", wakeProof); code != ExitOK {
				t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
			}
			if len(r.calls) != 0 {
				t.Fatalf("calls = %+v", r.calls)
			}
			if left, _ := inbox.Unread(d.Paths, wakeProof); len(left) != 1 {
				t.Fatalf("unread = %+v", left)
			}
		})
	}
}

func TestWakeFailureKeepsRepliesUnread(t *testing.T) {
	d, r := wakeDeps(t, hermesConfig+"\n[wake]\ncodex = [\"/opt/codex\", \"exec\", \"resume\", \"{session}\", \"{prompt}\"]\n",
		proof.Record{RepoRoot: "/repo", Agent: "codex", SessionID: "s"})
	r.err = errors.New("exit status 1")
	writeEntry(t, d, inbox.Entry{Text: "fix it", ReceivedAt: d.Now()})
	if _, code := runOut(t, d, "wake", wakeProof); code != ExitErr {
		t.Fatalf("exit = %d", code)
	}
	if len(r.calls) != 1 || r.calls[0].name != "/opt/codex" || r.calls[0].args[2] != "s" {
		t.Fatalf("calls = %+v", r.calls)
	}
	if left, _ := inbox.Unread(d.Paths, wakeProof); len(left) != 1 {
		t.Fatalf("unread = %+v", left)
	}
}

func TestListenerReplyStartsWake(t *testing.T) {
	d, _, _ := testDeps(t)
	d.Exe = "/opt/sigillum"
	var got []string
	d.Detach = func(name string, args ...string) error {
		got = append([]string{name}, args...)
		return nil
	}
	d.wakeLater("p1")
	if strings.Join(got, " ") != "/opt/sigillum wake p1" {
		t.Fatalf("detached %v", got)
	}
}

func claudeOnPath(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), nil, 0o700); err != nil {
		t.Fatal(err)
	}
	return bin
}

func wakeCommands(r *wakeRunner) []string {
	out := make([]string, len(r.calls))
	for i, c := range r.calls {
		out[i] = strings.Join(c.args, " ")
		if len(out[i]) > 40 {
			out[i] = out[i][:40]
		}
	}
	return out
}

func TestWakeStopsAnIdleBackgroundSessionSoTheResumeContinuesIt(t *testing.T) {
	bin := claudeOnPath(t)
	d, r := wakeDeps(t, hermesConfig, proof.Record{
		Project: "myapp", RepoRoot: "/repo", Agent: "claude", SessionID: "sess-1", Summary: "s", Path: bin,
	})
	r.agents = []string{`[{"pid": 42, "id": "sess1abc", "kind": "background", "sessionId": "sess-1", "status": "idle", "state": "done"}]`}
	writeEntry(t, d, inbox.Entry{Text: "please check again", ReceivedAt: d.Now()})

	if _, code := runOut(t, d, "wake", wakeProof); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	got := wakeCommands(r)
	if len(got) != 3 || got[0] != "agents --json --all" || got[1] != "stop sess1abc" || !strings.HasPrefix(got[2], "--bg --resume sess-1") {
		t.Fatalf("commands = %q", got)
	}
}

func TestWakeLetsAWorkingBackgroundSessionFinishItsTurnFirst(t *testing.T) {
	bin := claudeOnPath(t)
	d, r := wakeDeps(t, hermesConfig, proof.Record{
		Project: "myapp", RepoRoot: "/repo", Agent: "claude", SessionID: "sess-1", Summary: "s", Path: bin,
	})
	r.agents = []string{
		`[{"pid": 42, "id": "sess1abc", "kind": "background", "sessionId": "sess-1", "status": "busy", "state": "working"}]`,
		`[{"pid": 42, "id": "sess1abc", "kind": "background", "sessionId": "sess-1", "status": "idle", "state": "done"}]`,
	}
	writeEntry(t, d, inbox.Entry{Text: "please check again", ReceivedAt: d.Now()})

	if _, code := runOut(t, d, "wake", wakeProof); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	got := wakeCommands(r)
	if len(got) != 4 || got[0] != "agents --json --all" || got[1] != "agents --json --all" || got[2] != "stop sess1abc" {
		t.Fatalf("commands = %q", got)
	}
}

func TestWakeHoldsRepliesForASessionOpenInAChat(t *testing.T) {
	bin := claudeOnPath(t)
	d, r := wakeDeps(t, hermesConfig, proof.Record{
		Project: "myapp", RepoRoot: "/repo", Agent: "claude", SessionID: "sess-1", Summary: "s", Path: bin,
	})
	r.agents = []string{`[{"pid": 42, "kind": "interactive", "sessionId": "sess-1", "status": "idle"}]`}
	writeEntry(t, d, inbox.Entry{Text: "again", ReceivedAt: d.Now()})
	if _, code := runOut(t, d, "wake", wakeProof); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if got := wakeCommands(r); len(got) != 1 || got[0] != "agents --json --all" {
		t.Fatalf("commands = %q", got)
	}
	if left, _ := inbox.Unread(d.Paths, wakeProof); len(left) != 1 {
		t.Fatalf("unread = %+v", left)
	}
}

func TestWakeLeavesStoppedSessionsAlone(t *testing.T) {
	for name, agents := range map[string]string{
		"stopped":             `[{"id": "sess1abc", "kind": "background", "sessionId": "sess-1", "state": "stopped"}]`,
		"interactive, exited": `[{"kind": "interactive", "sessionId": "sess-1"}]`,
		"unparsable":          `not json`,
	} {
		t.Run(name, func(t *testing.T) {
			bin := claudeOnPath(t)
			d, r := wakeDeps(t, hermesConfig, proof.Record{
				Project: "myapp", RepoRoot: "/repo", Agent: "claude", SessionID: "sess-1", Summary: "s", Path: bin,
			})
			r.agents = []string{agents}
			writeEntry(t, d, inbox.Entry{Text: "again", ReceivedAt: d.Now()})
			if _, code := runOut(t, d, "wake", wakeProof); code != ExitOK {
				t.Fatalf("exit = %d", code)
			}
			got := wakeCommands(r)
			if len(got) != 2 || !strings.HasPrefix(got[1], "--bg --resume sess-1") {
				t.Fatalf("commands = %q", got)
			}
		})
	}
}

func TestWakeReactsToTheRepliesItDelivered(t *testing.T) {
	bin := claudeOnPath(t)
	d, _ := wakeDeps(t, hermesConfig, proof.Record{
		Project: "myapp", RepoRoot: "/repo", Agent: "claude", SessionID: "sess-1", Summary: "s", Path: bin,
	})
	s := &fakeSender{}
	d.NewSender = func(config.Config, string) (transport.Sender, error) { return s, nil }
	writeEntry(t, d, inbox.Entry{Text: "make it bigger", MessageID: "1940", ReceivedAt: d.Now()})
	writeEntry(t, d, inbox.Entry{Reaction: "👍", MessageID: "1941", ReceivedAt: d.Now()})

	if _, code := runOut(t, d, "wake", wakeProof); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	if strings.Join(s.reactions, ",") != "1940 👀" {
		t.Fatalf("reactions = %q", s.reactions)
	}
}

func TestFailedWakeDoesNotReact(t *testing.T) {
	bin := claudeOnPath(t)
	d, r := wakeDeps(t, hermesConfig, proof.Record{
		Project: "myapp", RepoRoot: "/repo", Agent: "claude", SessionID: "sess-1", Summary: "s", Path: bin,
	})
	r.err = errors.New("boom")
	s := &fakeSender{}
	d.NewSender = func(config.Config, string) (transport.Sender, error) { return s, nil }
	writeEntry(t, d, inbox.Entry{Text: "again", MessageID: "1940", ReceivedAt: d.Now()})

	runOut(t, d, "wake", wakeProof)
	if len(s.reactions) != 0 {
		t.Fatalf("reactions = %q", s.reactions)
	}
}
