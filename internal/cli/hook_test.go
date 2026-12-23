package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/hook"
	"github.com/prof18/sigillum/internal/proof"
	"github.com/prof18/sigillum/internal/session"
)

// hookRun runs one hook command with stdin and returns its stdout.
func hookRun(t *testing.T, d Deps, stdin string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	d.Stdout = &out
	d.Stdin = strings.NewReader(stdin)
	if code := Execute(d, append([]string{"hook"}, args...)); code != ExitOK {
		t.Fatalf("%v: exit = %d, stderr = %v", args, code, d.Stderr)
	}
	return out.String()
}

func claudeInput(cwd string) string {
	b, _ := json.Marshal(map[string]any{
		"session_id": "sess-claude-1", "transcript_path": "/tmp/t/sess-claude-1.jsonl", "cwd": cwd,
		"hook_event_name": "Stop", "stop_hook_active": false, "last_assistant_message": "done",
	})
	return string(b)
}

func codexInput(cwd string) string {
	b, _ := json.Marshal(map[string]any{
		"session_id": "sess-codex-1", "transcript_path": "/tmp/t/rollout-1.jsonl", "cwd": cwd,
		"hook_event_name": "Stop", "model": "gpt", "stop_hook_active": true, "turn_id": "turn-1",
		"last_assistant_message": "done",
	})
	return string(b)
}

func edit(t *testing.T, repo, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func blocks(t *testing.T, out string) bool {
	t.Helper()
	var got struct{ Decision, Reason string }
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %q", out)
	}
	if got.Decision == "block" {
		if !strings.Contains(got.Reason, "no proof was sent") {
			t.Fatalf("reason = %q", got.Reason)
		}
		return true
	}
	if strings.TrimSpace(out) != "{}" {
		t.Fatalf("allow output = %q", out)
	}
	return false
}

func hookDeps(t *testing.T, cfg string) Deps {
	t.Helper()
	return sendDeps(t, cfg, &fakeSender{ids: []string{"987"}})
}

func TestHookParsesAgentInput(t *testing.T) {
	for _, tt := range []struct{ agent, input, id string }{
		{"claude", claudeInput(""), "sess-claude-1"},
		{"codex", codexInput(""), "sess-codex-1"},
	} {
		t.Run(tt.agent, func(t *testing.T) {
			repo := gitInit(t)
			d := hookDeps(t, "")
			in := strings.Replace(tt.input, `"cwd":""`, `"cwd":"`+repo+`"`, 1)
			if out := hookRun(t, d, in, "session-start", "--agent", tt.agent); out != "" {
				t.Fatalf("session-start printed %q", out)
			}
			s, ok, err := session.LoadSession(d.Paths, tt.agent, tt.id)
			if err != nil || !ok || s.Root != repo || s.Baseline == "" {
				t.Fatalf("session = %+v ok=%v err=%v", s, ok, err)
			}
			edit(t, repo, "a.txt", "a")
			out := hookRun(t, d, in, "stop", "--agent", tt.agent)
			if !blocks(t, out) || !strings.Contains(out, "--session "+tt.id) {
				t.Fatalf("stop = %q", out)
			}
		})
	}
}

func TestHookSessionIDFallsBackToTranscript(t *testing.T) {
	got := hook.Payload{TranscriptPath: "/tmp/t/rollout-9.jsonl"}.ID()
	if got != "rollout-9" {
		t.Fatalf("id = %q", got)
	}
	if got := (hook.Payload{}).ID(); got != "unknown" {
		t.Fatalf("id = %q", got)
	}
}

func TestHookFlagsOverrideStdin(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, "")
	hookRun(t, d, claudeInput("/nonexistent"), "session-start", "--agent", "claude", "--session-id", "flag-id", "--cwd", repo)
	s, ok, _ := session.LoadSession(d.Paths, "claude", "flag-id")
	if !ok || s.Root != repo {
		t.Fatalf("session = %+v ok=%v", s, ok)
	}
}

func TestHookOutsideRepoAllows(t *testing.T) {
	d := hookDeps(t, "")
	dir := t.TempDir()
	if out := hookRun(t, d, "", "stop", "--agent", "pi", "--session-id", "p1", "--cwd", dir); blocks(t, out) {
		t.Fatal("blocked outside a repo")
	}
	if out := hookRun(t, d, "", "session-start", "--agent", "pi", "--session-id", "p1", "--cwd", dir); out != "" {
		t.Fatalf("session-start printed %q", out)
	}
}

func TestHookMalformedInputAllows(t *testing.T) {
	d := hookDeps(t, "")
	if out := hookRun(t, d, "{not json", "stop", "--agent", "claude"); blocks(t, out) {
		t.Fatal("blocked")
	}
	if out := hookRun(t, d, "", "stop", "--agent", "nobody", "--cwd", gitInit(t)); blocks(t, out) {
		t.Fatal("blocked an unknown agent")
	}
	if out := hookRun(t, d, "", "stop", "--agent", "claude", "--bogus"); blocks(t, out) {
		t.Fatal("blocked on an unknown flag")
	}
}

func TestHookSecondSessionStartKeepsBaseline(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, "")
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "a.txt", "a")
	// Claude fires SessionStart again on resume, /clear and compaction.
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	if !blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("stop did not block after a repeated session-start")
	}
}

func TestHookFlow(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, "")
	args := []string{"--agent", "codex", "--session-id", "s1", "--cwd", repo}
	stop := func() bool { return blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) }

	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	if stop() {
		t.Fatal("blocked without changes")
	}
	edit(t, repo, "a.txt", "a")
	if !stop() {
		t.Fatal("edit did not block")
	}
	if stop() {
		t.Fatal("blocked the same change twice")
	}
	log, _ := os.ReadFile(d.Paths.Log())
	if !strings.Contains(string(log), "hook-unanswered") {
		t.Fatalf("log = %s", log)
	}
}

// A launcher that sets SIGILLUM_DEFER_PROOF=1 takes over asking for proof:
// the stop hook lets every stop through and remembers nothing, so the same
// change still blocks in a session without the variable.
func TestHookDeferProofNeverBlocks(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, "")
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	stop := func() bool { return blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) }

	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "a.txt", "a")

	t.Setenv("SIGILLUM_DEFER_PROOF", "1")
	if stop() {
		t.Fatal("blocked a session that defers proof")
	}
	log, _ := os.ReadFile(d.Paths.Log())
	if !strings.Contains(string(log), "hook-deferred") {
		t.Fatalf("log = %s", log)
	}

	t.Setenv("SIGILLUM_DEFER_PROOF", "0")
	if !stop() {
		t.Fatal("a value other than 1 deferred proof")
	}
}

func TestSkipClears(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, "")
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "README.md", "docs")
	if code := Execute(d, []string{"skip", "docs", "--dir", repo}); code != ExitOK {
		t.Fatalf("skip exit = %d, stderr = %v", code, d.Stderr)
	}
	if blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("blocked after skip")
	}
}

func TestSendClears(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, hermesConfig)
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "screen.txt", "v2")
	if code := Execute(d, []string{"send", pngFile(t), "--summary", "x", "--dir", repo}); code != ExitOK {
		t.Fatalf("send exit = %d, stderr = %v", code, d.Stderr)
	}
	if blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("blocked after send")
	}
	r, _ := session.LoadRepo(d.Paths, repo)
	if r.LastProofID == "" {
		t.Fatalf("repo = %+v", r)
	}
}

func TestSendDoesNotClearEditsDuringUpload(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"987"}}
	d := sendDeps(t, hermesConfig, s)
	s.onSend = func() { edit(t, repo, "screen.txt", "edited during upload") }
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "screen.txt", "v2")
	if code := Execute(d, []string{"send", pngFile(t), "--summary", "x", "--dir", repo}); code != ExitOK {
		t.Fatalf("send exit = %d", code)
	}
	if !blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("an edit made during the upload was cleared")
	}
}

func TestPartialSendDoesNotClear(t *testing.T) {
	repo := gitInit(t)
	s := &fakeSender{ids: []string{"987"}, err: os.ErrDeadlineExceeded}
	d := sendDeps(t, hermesConfig, s)
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "screen.txt", "v2")
	if code := Execute(d, []string{"send", pngFile(t), "--summary", "x", "--dir", repo}); code == ExitOK {
		t.Fatal("partial send succeeded")
	}
	if !blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("a partial send cleared the change")
	}
}

func TestHookDisabledProjectNeverBlocks(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, "disabled_projects = [\""+repo+"\"]\n")
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "a.txt", "a")
	if blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("blocked in a disabled project")
	}
}

func TestHookNeedsNoValidConfig(t *testing.T) {
	for name, cfg := range map[string]string{
		"no config":          "",
		"empty backend":      "backend = \"telegram\"\n[telegram]\n",
		"unparseable config": "backend = [",
	} {
		t.Run(name, func(t *testing.T) {
			repo := gitInit(t)
			d := hookDeps(t, cfg)
			args := []string{"--agent", "pi", "--session-id", "s1", "--cwd", repo}
			hookRun(t, d, "", append([]string{"session-start"}, args...)...)
			edit(t, repo, "a.txt", "a")
			if !blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
				t.Fatal("did not block")
			}
		})
	}
}

func TestSkipNoUIStopsAskingForTheRepo(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, "")
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "main.go", "package main")
	if !blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("first change should block")
	}
	if code := Execute(d, []string{"skip", "--no-ui", "a CLI with no UI", "--dir", repo}); code != ExitOK {
		t.Fatalf("skip --no-ui exit = %d, stderr = %v", code, d.Stderr)
	}
	// A later, different change in a new session is never blocked.
	args2 := []string{"--agent", "codex", "--session-id", "s2", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args2...)...)
	edit(t, repo, "other.go", "package main // more")
	if blocks(t, hookRun(t, d, "", append([]string{"stop"}, args2...)...)) {
		t.Fatal("blocked in a no-UI repository")
	}
}

func TestUICommandStatusAndUndo(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, "")
	run := func(args ...string) string {
		var out strings.Builder
		dd := d
		dd.Stdout = &out
		if code := Execute(dd, args); code != ExitOK {
			t.Fatalf("%v: exit = %d, stderr = %v", args, code, d.Stderr)
		}
		return out.String()
	}
	if got := run("ui", "--dir", repo); !strings.Contains(got, "has a UI") {
		t.Fatalf("status = %q", got)
	}
	run("ui", "off", "server only", "--dir", repo)
	if got := run("ui", "--dir", repo); !strings.Contains(got, "no UI") || !strings.Contains(got, "server only") {
		t.Fatalf("status = %q", got)
	}
	run("ui", "on", "--dir", repo)
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "a.txt", "a")
	if !blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("ui on did not restore enforcement")
	}
	if code := Execute(d, []string{"ui", "off", "--dir", repo}); code != ExitUsage {
		t.Fatalf("ui off without a reason: exit = %d", code)
	}
}

func TestUIOnMidSessionStillNeedsProof(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, "")
	if code := Execute(d, []string{"ui", "off", "was a CLI", "--dir", repo}); code != ExitOK {
		t.Fatal("ui off failed")
	}
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "index.html", "<h1>now with a UI</h1>")
	if code := Execute(d, []string{"ui", "on", "--dir", repo}); code != ExitOK {
		t.Fatal("ui on failed")
	}
	if !blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("the change that added a UI was let through without proof")
	}
}

func TestUITooManyArgsIsUsage(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, "")
	if code := Execute(d, []string{"ui", "off", "a", "b", "--dir", repo}); code != ExitUsage {
		t.Fatalf("exit = %d", code)
	}
}

func TestStopAsksOnceForTheSkippedWait(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, hermesConfig)
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "screen.txt", "v2")
	if code := Execute(d, []string{"send", reviewed(t, d, capturedPNG(t, d)), "--summary", "x", "--agent", "claude", "--session", "s1", "--platforms", "desktop", "--dir", repo}); code != ExitOK {
		t.Fatalf("send exit = %d, stderr = %v", code, d.Stderr)
	}
	recs, _ := proof.List(d.Paths)
	var got struct{ Decision, Reason string }
	if err := json.Unmarshal([]byte(hookRun(t, d, "", append([]string{"stop"}, args...)...)), &got); err != nil {
		t.Fatal(err)
	}
	if got.Decision != "block" || !strings.Contains(got.Reason, "sigillum wait "+recs[0].ID+" --background") {
		t.Fatalf("stop = %+v", got)
	}
	if blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("asked for the wait twice")
	}
}

func TestStopDoesNotAskForTheWaitOfALocalProof(t *testing.T) {
	if stopAsksForWaitOfProofSentBy(t, config.BackendLocal) {
		t.Fatal("asked for the wait of a local proof")
	}
}

func TestStopDoesNotAskForTheWaitOfAPlannotatorProof(t *testing.T) {
	if stopAsksForWaitOfProofSentBy(t, config.BackendPlannotator) {
		t.Fatal("asked for the wait of a plannotator proof: Plannotator delivers its reply")
	}
}

// stopAsksForWaitOfProofSentBy sends a proof under a hermes config, records it
// as sent through backend, and reports whether the stop hook then blocks.
func stopAsksForWaitOfProofSentBy(t *testing.T, backend string) bool {
	t.Helper()
	repo := gitInit(t)
	d := hookDeps(t, hermesConfig)
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "screen.txt", "v2")
	if code := Execute(d, []string{"send", reviewed(t, d, capturedPNG(t, d)), "--summary", "x", "--agent", "claude", "--session", "s1", "--platforms", "desktop", "--dir", repo}); code != ExitOK {
		t.Fatalf("send exit = %d, stderr = %v", code, d.Stderr)
	}
	recs, err := proof.List(d.Paths)
	if err != nil || len(recs) == 0 {
		t.Fatalf("List = %v, %v", recs, err)
	}
	rec := recs[0]
	rec.Backend = backend
	if err := proof.Save(d.Paths, rec); err != nil {
		t.Fatal(err)
	}
	return blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...))
}

func TestStopDoesNotAskForTheWaitAfterASwitchToLocal(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, hermesConfig)
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "screen.txt", "v2")
	if code := Execute(d, []string{"send", reviewed(t, d, capturedPNG(t, d)), "--summary", "x", "--agent", "claude", "--session", "s1", "--platforms", "desktop", "--dir", repo}); code != ExitOK {
		t.Fatalf("send exit = %d, stderr = %v", code, d.Stderr)
	}
	if err := os.WriteFile(d.Paths.Config, []byte("backend = \"local\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("asked for the wait after switching to local")
	}
}

func TestStopAllowsOnceTheWaitStarted(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, hermesConfig)
	clock := &fakeClock{now: d.Now()}
	d.Now, d.Sleep = clock.Now, clock.Sleep
	args := []string{"--agent", "codex", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "screen.txt", "v2")
	if code := Execute(d, []string{"send", reviewed(t, d, capturedPNG(t, d)), "--summary", "x", "--agent", "codex", "--session", "s1", "--platforms", "desktop", "--dir", repo}); code != ExitOK {
		t.Fatalf("send exit = %d, stderr = %v", code, d.Stderr)
	}
	if code := Execute(d, []string{"wait", "--dir", repo, "--timeout", "2s"}); code != ExitOK {
		t.Fatalf("wait exit = %d", code)
	}
	if blocks(t, hookRun(t, d, "", append([]string{"stop"}, args...)...)) {
		t.Fatal("blocked after the wait")
	}
}

func TestPromptHookCancelsTheSessionsWait(t *testing.T) {
	repo := gitInit(t)
	d := hookDeps(t, hermesConfig)
	clock := &fakeClock{now: d.Now()}
	d.Now, d.Sleep = clock.Now, clock.Sleep
	args := []string{"--agent", "claude", "--session-id", "s1", "--cwd", repo}
	hookRun(t, d, "", append([]string{"session-start"}, args...)...)
	edit(t, repo, "screen.txt", "v2")
	if code := Execute(d, []string{"send", reviewed(t, d, capturedPNG(t, d)), "--summary", "x", "--agent", "claude", "--session", "s1", "--platforms", "desktop", "--dir", repo}); code != ExitOK {
		t.Fatalf("send exit = %d, stderr = %v", code, d.Stderr)
	}
	other := []string{"--agent", "claude", "--session-id", "s2", "--cwd", repo}
	clock.onSleep = func(time.Time) {
		switch len(clock.slept) {
		case 1:
			// Another session's prompt leaves this wait alone.
			if out := hookRun(t, d, "", append([]string{"prompt"}, other...)...); out != "" {
				t.Errorf("prompt printed %q", out)
			}
		case 2:
			if out := hookRun(t, d, "", append([]string{"prompt"}, args...)...); out != "" {
				t.Errorf("prompt printed %q", out)
			}
		}
	}
	out, code := runOut(t, d, "wait", "--dir", repo, "--background")
	if code != ExitOK || out != "RESOLVED_IN_CHAT\n" {
		t.Fatalf("exit=%d out=%q", code, out)
	}
	if len(clock.slept) != 2 {
		t.Fatalf("slept = %v", clock.slept)
	}
}
