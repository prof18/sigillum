package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/hook"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/proof"
	"github.com/prof18/sigillum/internal/session"
)

// ExitRewake is the status `sigillum hook rewake` exits with after printing
// the replies to stderr: on it, Claude Code wakes the session of an
// asyncRewake hook with that text, and the Pi extension starts a turn with it.
const ExitRewake = 2

// Polling of `sigillum hook rewake`.
const (
	rewakePoll = 2 * time.Second
	// rewakeRefresh is how often the session's proofs are listed again.
	rewakeRefresh = time.Minute
	// rewakeMax ends a listener the session left idle this long, before
	// Claude Code's 24-hour hook timeout kills it.
	rewakeMax = 23 * time.Hour
)

// rewakeExit carries the prompt that makes Execute exit with ExitRewake.
type rewakeExit struct{ prompt string }

func (rewakeExit) Error() string { return "rewake" }

// shells may stand between the agent and the hook when the agent runs the
// hook command through `sh -c`.
var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true}

// newHookRewake builds `sigillum hook rewake`. Like the other hooks it never
// fails: errors are logged and it exits 0, since a status 2 wakes the agent.
func newHookRewake(d Deps) *cobra.Command {
	var agent, sessionID string
	cmd := &cobra.Command{
		Use:                "rewake",
		Short:              "Wait in the background for late replies to this session's proofs and wake the open session with them",
		Args:               cobra.NoArgs,
		FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
		RunE: func(cmd *cobra.Command, _ []string) error {
			prompt, err := runRewake(cmd.Context(), d, agent, sessionID)
			if err != nil {
				logfile.Event(d.Paths.Log(), d.Now(), "hook-error", "event", "rewake", "agent", agent, "error", err.Error())
				return nil
			}
			if prompt == "" {
				return nil
			}
			return rewakeExit{prompt}
		},
	}
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		logfile.Event(d.Paths.Log(), d.Now(), "hook-error", "event", "rewake", "error", err.Error())
		return nil
	})
	f := cmd.Flags()
	f.StringVar(&agent, "agent", "", "claude or pi")
	f.StringVar(&sessionID, "session-id", "", "session id (overrides stdin)")
	return cmd
}

// runRewake waits, while the agent that started it runs, for unread replies to
// the proofs its session sent. It returns the prompt for them, or "" when it
// stops without any: the agent exited, a newer listener of the session took
// over, or rewakeMax passed.
func runRewake(ctx context.Context, d Deps, agent, sessionID string) (string, error) {
	switch agent {
	case "claude", "pi":
	default:
		return "", fmt.Errorf("unsupported agent %q", agent)
	}
	// Nothing can reply to an unattended run, so there is nothing to listen
	// for; holding the session's rewake lock for its whole life is waste.
	if task, ok := unattendedSession(); ok {
		logfile.Event(d.Paths.Log(), d.Now(), "rewake-unattended", "agent", agent, "task", task)
		return "", nil
	}
	payload, err := hook.Parse(hookStdin(d.Stdin))
	if err != nil {
		return "", fmt.Errorf("hook input: %w", err)
	}
	if sessionID == "" {
		sessionID = payload.ID()
	}
	if sessionID == "" || sessionID == "unknown" {
		return "", nil
	}
	cfg, err := config.Load(d.Paths)
	if err != nil {
		return "", err
	}
	if cfg.Wake.Disabled || cfg.Backend == config.BackendExec {
		return "", nil
	}

	alive := hostWatch(ctx, d)
	owner := session.RewakeOwner(d.Paths, agent, sessionID)
	token := fmt.Sprintf("%d-%d", os.Getpid(), d.Now().UnixNano())
	if err := os.MkdirAll(filepath.Dir(owner), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(owner, []byte(token), 0o600); err != nil {
		return "", err
	}
	current := func() bool {
		data, err := os.ReadFile(owner)
		return err == nil && string(data) == token
	}

	// The previous listener holds the lock until its next poll sees the new
	// owner, so the session is never left without one in between.
	var prompt string
	err = lockfile.With(session.RewakeLock(d.Paths, agent, sessionID), func() error {
		var err error
		prompt, err = listenForReplies(ctx, d, cfg, agent, sessionID, func() bool { return alive() && current() })
		return err
	})
	return prompt, err
}

func listenForReplies(ctx context.Context, d Deps, cfg config.Config, agent, sessionID string, keep func() bool) (string, error) {
	sleep := d.Sleep
	if sleep == nil {
		sleep = realSleep
	}
	start := d.Now()
	var recs []proof.Record
	var listed time.Time
	for {
		if !keep() || d.Now().Sub(start) >= rewakeMax {
			return "", nil
		}
		if listed.IsZero() || d.Now().Sub(listed) >= rewakeRefresh {
			all, err := proof.List(d.Paths)
			if err != nil {
				return "", err
			}
			recs = recs[:0]
			for _, r := range all {
				if r.Agent == agent && r.SessionID == sessionID {
					recs = append(recs, r)
				}
			}
			listed = d.Now()
		}
		for _, rec := range recs {
			entries, err := claimLateReplies(ctx, d, cfg, rec.ID)
			if err != nil {
				return "", err
			}
			if len(entries) == 0 {
				continue
			}
			prompt, err := wakePrompt(rec, entries, cfg.ApprovalWords())
			if err != nil {
				_ = inbox.MarkUnread(entries)
				return "", err
			}
			logfile.Event(d.Paths.Log(), d.Now(), "rewake", "proof", rec.ID, "agent", agent, "session", sessionID, "replies", strconv.Itoa(len(entries)))
			ackReplies(ctx, d, cfg, rec.Project, entries)
			return prompt, nil
		}
		if err := sleep(ctx, rewakePoll); err != nil {
			return "", err
		}
	}
}

// claimLateReplies claims a proof's unread replies the way `sigillum wake`
// does, and under the same lock, so a reply goes to one of them only. Cheap
// checks come first, since it runs on every poll.
func claimLateReplies(ctx context.Context, d Deps, cfg config.Config, proofID string) ([]inbox.Entry, error) {
	unread, err := inbox.Unread(d.Paths, proofID)
	if err != nil || len(unread) == 0 {
		return nil, err
	}
	if allApprove(unread, cfg.ApprovalWords()) && inbox.Pending(d.Paths, proofID, d.Now()) == 0 {
		return nil, nil
	}
	if free, err := lockfile.Try(d.Paths.WaitLock(proofID), func() error { return nil }); err != nil || !free {
		return nil, err // a `sigillum wait` takes them
	}
	var entries []inbox.Entry
	err = lockfile.With(d.Paths.WakeLock(proofID), func() error {
		var err error
		entries, err = claimReplies(ctx, d, proofID, cfg.ApprovalWords(), nil)
		return err
	})
	return entries, err
}

// hostWatch reports, on each call, whether the agent that started this process
// still runs. The agent is the parent, or the parent's parent when the hook
// command ran through a shell.
func hostWatch(ctx context.Context, d Deps) func() bool {
	getppid := d.Getppid
	if getppid == nil {
		getppid = os.Getppid
	}
	isAlive := d.Alive
	if isAlive == nil {
		isAlive = func(pid int) bool {
			err := syscall.Kill(pid, 0)
			return err == nil || err == syscall.EPERM
		}
	}
	parent := getppid()
	host := parent
	out, _, err := d.Runner.Run(ctx, nil, "", "ps", "-o", "ppid=,comm=", "-p", strconv.Itoa(parent))
	if fields := strings.Fields(string(out)); err == nil && len(fields) >= 2 && shells[strings.TrimPrefix(filepath.Base(fields[1]), "-")] {
		if pid, err := strconv.Atoi(fields[0]); err == nil && pid > 1 {
			host = pid
		}
	}
	return func() bool {
		return getppid() == parent && (host == parent || isAlive(host))
	}
}
