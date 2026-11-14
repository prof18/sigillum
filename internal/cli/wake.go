package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/proof"
	"github.com/prof18/sigillum/internal/session"
)

// WakePrompt is what a resumed agent is told; the %s are the proof id, its
// summary and the FEEDBACK block.
const WakePrompt = "sigillum: the user replied on their phone to your proof %s (%q) after you had stopped waiting for a reply.\n" +
	"%s" +
	"Treat it as the user's next instruction for this repository: open any listed media files, apply it, then send new proof and run `sigillum wait` as the sigillum skill says."

func newWake(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "wake PROOF_ID",
		Short: "Resume the agent that sent a proof with the replies no `sigillum wait` picked up (run by the reply writers)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWake(cmd.Context(), d, args[0])
		},
	}
}

// runWake collects a proof's unread replies once they are quiet and, when no
// `sigillum wait` is listening for them, resumes the agent session that sent
// the proof with the replies as its prompt. Runs of one proof take turns, so a
// burst of replies wakes the agent once.
func runWake(ctx context.Context, d Deps, proofID string) error {
	cfg, err := config.Load(d.Paths)
	if err != nil {
		return err
	}
	if cfg.Wake.Disabled || cfg.Backend == config.BackendExec {
		return nil
	}
	rec, err := proof.Load(d.Paths, proofID)
	if err != nil {
		return err
	}
	command := cfg.Wake.Command(rec.Agent)
	if rec.SessionID == "" || len(command) == 0 {
		logfile.Event(d.Paths.Log(), d.Now(), "wake-skip", "proof", rec.ID, "agent", rec.Agent, "reason", "no agent session to resume")
		return nil
	}

	// The open session's `sigillum hook rewake` takes the replies: resuming
	// it from here would start a copy of it.
	listening := func() bool {
		free, err := lockfile.Try(session.RewakeLock(d.Paths, rec.Agent, rec.SessionID), func() error { return nil })
		return err == nil && !free
	}
	var entries []inbox.Entry
	err = lockfile.With(d.Paths.WakeLock(rec.ID), func() error {
		if listening() {
			logfile.Event(d.Paths.Log(), d.Now(), "wake-rewake", "proof", rec.ID, "agent", rec.Agent, "session", rec.SessionID)
			return nil
		}
		var err error
		entries, err = claimReplies(ctx, d, rec.ID, cfg.ApprovalWords(), listening)
		return err
	})
	if err != nil || len(entries) == 0 {
		return err
	}

	prompt, err := wakePrompt(rec, entries, cfg.ApprovalWords())
	if err != nil {
		return err
	}
	argv := make([]string, len(command))
	for i, a := range command {
		argv[i] = strings.NewReplacer(config.WakeSession, rec.SessionID, config.WakePrompt, prompt).Replace(a)
	}
	env := os.Environ()
	if rec.Path != "" {
		env = append(env, "PATH="+rec.Path)
		argv[0] = lookPath(argv[0], rec.Path)
	}
	if rec.Agent == "claude" && filepath.Base(argv[0]) == "claude" {
		if open := freeBackgroundSession(ctx, d, env, rec.RepoRoot, argv[0], rec.SessionID); open {
			// Open in a chat with no rewake hook listening: the resume would
			// start a copy, so the replies wait for the chat's next turn, whose
			// rewake hook finds them unread.
			logfile.Event(d.Paths.Log(), d.Now(), "wake-open-chat", "proof", rec.ID, "session", rec.SessionID)
			return inbox.MarkUnread(entries)
		}
	}
	logfile.Event(d.Paths.Log(), d.Now(), "wake", "proof", rec.ID, "agent", rec.Agent, "session", rec.SessionID, "replies", strconv.Itoa(len(entries)))
	stdout, stderr, runErr := d.Runner.Run(ctx, env, rec.RepoRoot, argv[0], argv[1:]...)
	writeWakeLog(d, rec.ID, command, stdout, stderr, runErr)
	if runErr != nil {
		logfile.Event(d.Paths.Log(), d.Now(), "wake-failed", "proof", rec.ID, "agent", rec.Agent, "error", runErr.Error())
		// Leave the replies for `sigillum inbox` in the next session.
		if err := inbox.MarkUnread(entries); err != nil {
			return err
		}
		return fmt.Errorf("resume %s session %s: %w", rec.Agent, rec.SessionID, runErr)
	}
	ackReplies(ctx, d, cfg, rec.Project, entries)
	return nil
}

// wakePrompt is the prompt that hands entries, replies to rec, to its agent.
func wakePrompt(rec proof.Record, entries []inbox.Entry, words []string) (string, error) {
	var feedback bytes.Buffer
	if err := printReplies(&feedback, entries, words, "APPROVED"); err != nil {
		return "", err
	}
	return fmt.Sprintf(WakePrompt, rec.ID, rec.Summary, feedback.String()), nil
}

// claimReplies waits until the proof's replies are quiet, then marks them read
// and returns them, unless a `sigillum wait` holds them, they all approve, or
// yield (when not nil) reports that someone else takes them now.
func claimReplies(ctx context.Context, d Deps, proofID string, words []string, yield func() bool) ([]inbox.Entry, error) {
	unread, err := inbox.Unread(d.Paths, proofID)
	if err != nil {
		return nil, err
	}
	if len(unread) == 0 && inbox.Pending(d.Paths, proofID, d.Now()) == 0 {
		return nil, nil
	}
	sleep := d.Sleep
	if sleep == nil {
		sleep = realSleep
	}
	if _, err := collect(ctx, d, sleep, proofID, len(unread)); err != nil {
		return nil, err
	}
	var claimed []inbox.Entry
	free, err := lockfile.Try(d.Paths.WaitLock(proofID), func() error {
		// Read again under the lock: a wait that just ended may have taken them.
		entries, err := inbox.Unread(d.Paths, proofID)
		if err != nil || len(entries) == 0 || allApprove(entries, words) {
			return err
		}
		if yield != nil && yield() {
			return nil
		}
		claimed = entries
		return inbox.MarkRead(entries, d.Now())
	})
	if !free {
		logfile.Event(d.Paths.Log(), d.Now(), "wake-listening", "proof", proofID)
	}
	return claimed, err
}

// allApprove is true when every entry approves: an approval needs no agent.
func allApprove(entries []inbox.Entry, words []string) bool {
	for _, e := range entries {
		if inbox.Classify(e, words) != inbox.Approval {
			return false
		}
	}
	return true
}

// lookPath finds name in the PATH the agent had, since exec resolves a bare
// name with this process's PATH.
func lookPath(name, path string) string {
	if strings.Contains(name, "/") {
		return name
	}
	for _, dir := range filepath.SplitList(path) {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return p
		}
	}
	return name
}

// writeWakeLog keeps what the resumed agent printed. The prompt is left out:
// the replies stay in the inbox.
func writeWakeLog(d Deps, proofID string, command []string, stdout, stderr []byte, runErr error) {
	var b bytes.Buffer
	fmt.Fprintf(&b, "command: %s\n", strings.Join(command, " "))
	if runErr != nil {
		fmt.Fprintf(&b, "error: %v\n", runErr)
	}
	fmt.Fprintf(&b, "--- stdout\n%s\n--- stderr\n%s\n", stdout, stderr)
	dir := d.Paths.WakeLogs()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	name := fmt.Sprintf("%s-%d.log", proofID, d.Now().UnixNano())
	_ = os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o600)
}

// wakeLater starts `sigillum wake` for proofID in the background; reply
// writers call it after storing a reply. Failures are only logged.
func (d Deps) wakeLater(proofID string) {
	exe := d.Exe
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			logfile.Event(d.Paths.Log(), d.Now(), "wake-start-failed", "proof", proofID, "error", err.Error())
			return
		}
	}
	detach := d.Detach
	if detach == nil {
		detach = execx.Detach
	}
	if err := detach(exe, "wake", proofID); err != nil {
		logfile.Event(d.Paths.Log(), d.Now(), "wake-start-failed", "proof", proofID, "error", err.Error())
	}
}

// Claude Code background sessions stay alive after their turn, and
// `claude --bg --resume` then starts a copy beside them. Waiting for a busy
// session is bounded so a reply is never held back for long.
const (
	busyPoll  = 30 * time.Second
	busyPolls = 60
)

type claudeSession struct {
	PID       int    `json:"pid"`
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	SessionID string `json:"sessionId"`
	State     string `json:"state"`
}

// freeBackgroundSession stops sessionID when it is a running Claude Code
// background session that has finished its turn (its conversation is kept),
// so the resume continues it instead of starting a copy. A session still
// working gets time to finish its turn first. It reports open when the session
// is running in an interactive chat, which a resume cannot continue.
func freeBackgroundSession(ctx context.Context, d Deps, env []string, dir, claude, sessionID string) (open bool) {
	sleep := d.Sleep
	if sleep == nil {
		sleep = realSleep
	}
	for poll := 0; ; poll++ {
		s, ok := runningSession(ctx, d, env, dir, claude, sessionID)
		if !ok {
			return false
		}
		if s.Kind == "interactive" {
			return true
		}
		if s.State != "working" {
			if _, stderr, err := d.Runner.Run(ctx, env, dir, claude, "stop", s.ID); err != nil {
				logfile.Event(d.Paths.Log(), d.Now(), "wake-stop-failed", "session", sessionID, "error", strings.TrimSpace(err.Error()+" "+string(stderr)))
				return false
			}
			logfile.Event(d.Paths.Log(), d.Now(), "wake-stop", "session", sessionID, "id", s.ID)
			return false
		}
		if poll >= busyPolls || sleep(ctx, busyPoll) != nil {
			logfile.Event(d.Paths.Log(), d.Now(), "wake-busy", "session", sessionID)
			return false
		}
	}
}

// runningSession finds sessionID among the running Claude Code sessions: a
// background session, or an interactive one still open in a chat.
func runningSession(ctx context.Context, d Deps, env []string, dir, claude, sessionID string) (claudeSession, bool) {
	out, _, err := d.Runner.Run(ctx, env, dir, claude, "agents", "--json", "--all")
	if err != nil {
		return claudeSession{}, false
	}
	var sessions []claudeSession
	if json.Unmarshal(out, &sessions) != nil {
		return claudeSession{}, false
	}
	for _, s := range sessions {
		if s.SessionID != sessionID || s.PID <= 0 {
			continue
		}
		if s.Kind == "interactive" || s.Kind == "background" && s.ID != "" {
			return s, true
		}
	}
	return claudeSession{}, false
}
