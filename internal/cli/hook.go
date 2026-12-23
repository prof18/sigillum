package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/gitfp"
	"github.com/prof18/sigillum/internal/hook"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/memory"
	"github.com/prof18/sigillum/internal/project"
	"github.com/prof18/sigillum/internal/proof"
	"github.com/prof18/sigillum/internal/session"
)

// hookDeadline keeps a hook under the agents' 15 s hook timeout, so it always
// answers instead of being killed.
const hookDeadline = 12 * time.Second

// EnvDeferProof names the environment variable that the launcher of an agent
// session sets to "1" so that the stop hook never asks that session for
// proof: the launcher asks for it when the work is ready to be looked at.
const EnvDeferProof = "SIGILLUM_DEFER_PROOF"

func newHook(d Deps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hook",
		Short: "Agent hooks: record the session baseline, require proof before stopping, stop waits the user answered in chat, wake the open session with late replies",
	}
	cmd.AddCommand(newHookEvent(d, "session-start"), newHookEvent(d, "stop"), newHookEvent(d, "prompt"), newHookRewake(d))
	return cmd
}

// newHookEvent builds one hook. A hook must never trap the agent: every error,
// even a bad flag, is logged and answered with "allow", and the exit code is 0.
func newHookEvent(d Deps, event string) *cobra.Command {
	var agent, sessionID, cwd string
	answer := func(reason string) {
		// SessionStart and UserPromptSubmit stdout becomes agent context, so
		// session-start and prompt print nothing; Codex needs JSON on stdout from Stop.
		if event != "stop" {
			return
		}
		out := []byte("{}")
		if reason != "" {
			out, _ = json.Marshal(map[string]string{"decision": "block", "reason": reason})
		}
		_, _ = fmt.Fprintf(d.Stdout, "%s\n", out)
	}
	cmd := &cobra.Command{
		Use:                event,
		Short:              "Run the " + event + " hook for an agent",
		FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
		RunE: func(cmd *cobra.Command, _ []string) error {
			reason, err := runHook(cmd.Context(), d, event, agent, sessionID, cwd)
			if err != nil {
				logfile.Event(d.Paths.Log(), d.Now(), "hook-error", "event", event, "agent", agent, "error", err.Error())
			}
			answer(reason)
			return nil
		},
	}
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		logfile.Event(d.Paths.Log(), d.Now(), "hook-error", "event", event, "error", err.Error())
		answer("")
		return nil
	})
	f := cmd.Flags()
	f.StringVar(&agent, "agent", "", "claude, codex or pi")
	f.StringVar(&sessionID, "session-id", "", "session id (overrides stdin)")
	f.StringVar(&cwd, "cwd", "", "working directory (overrides stdin)")
	return cmd
}

// runHook returns the block reason, or "" to allow.
func runHook(ctx context.Context, d Deps, event, agent, sessionID, cwd string) (string, error) {
	switch agent {
	case "claude", "codex", "pi":
	default:
		return "", fmt.Errorf("unknown agent %q", agent)
	}
	// Scheduled tasks run unattended: no one is there to read a proof.
	if task, ok := unattendedSession(); ok {
		if event == "session-start" {
			logfile.Event(d.Paths.Log(), d.Now(), "hook-unattended", "event", event, "agent", agent, "task", task)
		}
		return "", nil
	}
	// The launcher of this session asks for proof itself. session-start still
	// records the baseline and prompt still cancels waits; only stop gives way.
	if event == "stop" && d.getenv(EnvDeferProof) == "1" {
		logfile.Event(d.Paths.Log(), d.Now(), "hook-deferred", "event", event, "agent", agent)
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, hookDeadline)
	defer cancel()

	payload, err := hook.Parse(hookStdin(d.Stdin))
	if err != nil {
		return "", fmt.Errorf("hook input: %w", err)
	}
	if sessionID == "" {
		sessionID = payload.ID()
	}
	if cwd == "" {
		cwd = payload.CWD
	}
	if event == "prompt" {
		cancelSessionWaits(d, agent, sessionID)
		return "", nil
	}
	if cwd == "" {
		cwd = "."
	}
	root, err := project.Root(ctx, d.Runner, cwd)
	if err != nil {
		return "", nil // not a repository: nothing to enforce
	}
	if !enabled(d, root) {
		return "", nil
	}
	// A repository marked as having no UI never needs proof; check before
	// hashing the tree so the stop hook stays instant. session-start still
	// records its baseline, so a `sigillum ui on` later in the task cannot
	// let the change that added the UI through.
	if event == "stop" {
		if repo, err := session.LoadRepo(d.Paths, root); err == nil && repo.NoUI {
			return "", nil
		}
	}
	fp, err := gitfp.Compute(ctx, d.Runner, root)
	if err != nil {
		return "", err
	}

	var reason string
	err = session.LockSession(d.Paths, agent, sessionID, func() error {
		s, has, err := session.LoadSession(d.Paths, agent, sessionID)
		if err != nil {
			return err
		}
		if event == "session-start" {
			// Claude Code also fires SessionStart on resume, /clear and
			// compaction, and Pi on reload: keep the task's first baseline.
			if has {
				return nil
			}
			return session.SaveSession(d.Paths, session.Session{Agent: agent, SessionID: sessionID, Root: root, Baseline: fp})
		}
		repo, err := session.LoadRepo(d.Paths, root)
		if err != nil {
			return err
		}
		dec := hook.Decide(hook.Input{
			Enabled: true, Agent: agent, SessionID: sessionID, Root: root, FP: fp,
			Session: s, HasSession: has, Repo: repo, MemoryLine: memoryLine(ctx, d, root),
			UnwaitedProof: unwaitedProof(d, agent, sessionID),
		})
		if dec.Save {
			if err := session.SaveSession(d.Paths, dec.Session); err != nil {
				return err
			}
		}
		switch {
		case dec.Block:
			reason = dec.Reason
			logfile.Event(d.Paths.Log(), d.Now(), "hook-block", "agent", agent, "session", sessionID, "root", root, "fp", fp)
		case dec.Unanswered:
			logfile.Event(d.Paths.Log(), d.Now(), "hook-unanswered", "agent", agent, "session", sessionID, "root", root, "fp", fp)
		}
		return nil
	})
	return reason, err
}

// unwaitedProof is the id of the proof this session sent in the last
// MaxBackgroundWait with no `sigillum wait` started and no reply read, or "".
// Older proofs are left to `sigillum wake`.
func unwaitedProof(d Deps, agent, sessionID string) string {
	if sessionID == "" || sessionID == "unknown" {
		return ""
	}
	if cfg, err := config.Load(d.Paths); err == nil && !cfg.HasReplyChannel() {
		return ""
	}
	recs, err := proof.List(d.Paths)
	if err != nil {
		return ""
	}
	for _, r := range recs {
		if r.Agent != agent || r.SessionID != sessionID {
			continue
		}
		if r.Backend == config.BackendLocal || r.Backend == config.BackendPlannotator {
			return ""
		}
		if d.Now().Sub(r.SentAt) > config.MaxBackgroundWait {
			return ""
		}
		if _, err := os.Stat(d.Paths.WaitLock(r.ID)); err == nil {
			return ""
		}
		entries, _ := inbox.All(d.Paths, r.ID)
		for _, e := range entries {
			if e.ReadAt != nil {
				return ""
			}
		}
		return r.ID
	}
	return ""
}

// cancelSessionWaits stops the background `sigillum wait`s of this session's
// recent proofs: the user just wrote in the agent's chat, so they are not
// answering on the reply channel. A reply that still comes there reaches `sigillum wake`.
func cancelSessionWaits(d Deps, agent, sessionID string) {
	if sessionID == "" || sessionID == "unknown" {
		return
	}
	recs, err := proof.List(d.Paths)
	if err != nil {
		logfile.Event(d.Paths.Log(), d.Now(), "hook-error", "event", "prompt", "error", err.Error())
		return
	}
	for _, r := range recs {
		if d.Now().Sub(r.SentAt) > config.MaxBackgroundWait {
			return
		}
		if r.Agent != agent || r.SessionID != sessionID {
			continue
		}
		if _, err := cancelWait(d, r.ID); err != nil {
			logfile.Event(d.Paths.Log(), d.Now(), "hook-error", "event", "prompt", "proof", r.ID, "error", err.Error())
		}
	}
}

// enabled reads the config without validating it, so an unfinished config
// never breaks a hook; an unparseable one counts as defaults.
func enabled(d Deps, root string) bool {
	cfg, err := config.Load(d.Paths)
	if err != nil {
		logfile.Event(d.Paths.Log(), d.Now(), "hook-config", "error", err.Error())
		return true
	}
	for _, p := range cfg.DisabledProjects {
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			p = resolved
		}
		if filepath.Clean(p) == root {
			return false
		}
	}
	return true
}

// hookStdin skips a terminal, so running a hook by hand does not wait for input.
func hookStdin(r io.Reader) io.Reader {
	if f, ok := r.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return nil
		}
	}
	return r
}

// memoryLine reads capture memory under the repository's main root, which
// every worktree shares.
func memoryLine(ctx context.Context, d Deps, root string) string {
	mainRoot, err := project.MainRoot(ctx, d.Runner, root)
	if err != nil {
		mainRoot = root
	}
	return memory.Line(d.Paths, mainRoot)
}
