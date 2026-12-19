package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/project"
	"github.com/prof18/sigillum/internal/proof"
)

// Polling of `sigillum wait`.
const (
	waitPoll = 2 * time.Second
	// replyQuiet is how long the inbox must stay unchanged, with no voice note
	// still being transcribed, before wait returns: a reply often arrives as
	// several messages (an album, a photo then a voice note).
	replyQuiet = 10 * time.Second
	// replyCollectMax caps collecting after the first reply.
	replyCollectMax = 90 * time.Second
)

func newWait(d Deps) *cobra.Command {
	var dir string
	var timeout time.Duration
	var background, cancel bool
	cmd := &cobra.Command{
		Use:   "wait [PROOF_ID]",
		Short: "Wait for the user's reply to a proof and print APPROVED, FEEDBACK, NO_FEEDBACK, RESOLVED_IN_CHAT, SHOW_IN_CHAT or REPLY_IN_INBOX",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(d.Paths)
			if err != nil {
				return err
			}
			if cancel {
				rec, err := targetProof(cmd.Context(), d, args, dir)
				if err != nil {
					return err
				}
				result := "NOT_WAITING"
				if ok, err := cancelWait(d, rec.ID); err != nil {
					return err
				} else if ok {
					result = "CANCELLED"
				}
				_, err = fmt.Fprintln(d.Stdout, result)
				return err
			}
			if cfg.Backend == config.BackendExec {
				_, err := fmt.Fprintln(d.Stdout, "NO_REPLY_CHANNEL")
				return err
			}
			rec, err := targetProof(cmd.Context(), d, args, dir)
			if err != nil {
				return err
			}
			if rec.Backend == config.BackendLocal {
				return printShowInChat(d.Stdout, rec)
			}
			if rec.Backend == config.BackendPlannotator {
				_, err := fmt.Fprintf(d.Stdout, "%s\n%s\n", replyInInbox, replyInInboxHint)
				return err
			}
			switch {
			case cmd.Flags().Changed("timeout"):
				if timeout <= 0 {
					return usageError{errors.New("--timeout must be positive")}
				}
			case background:
				if timeout, err = cfg.BackgroundWaitTimeout(); err != nil {
					return err
				}
			default:
				if timeout, err = cfg.WaitTimeout(); err != nil {
					return err
				}
			}
			// The lock tells the stop hook a wait was started, and tells
			// `sigillum wake` someone is listening for these replies.
			return lockfile.With(d.Paths.WaitLock(rec.ID), func() error {
				// A marker left by a cancel that raced the end of an earlier wait.
				if err := removeIfExists(d.Paths.WaitCancel(rec.ID)); err != nil {
					return err
				}
				entries, cancelled, err := pollInbox(cmd.Context(), d, rec.ID, timeout)
				if err != nil {
					return err
				}
				if cancelled {
					logfile.Event(d.Paths.Log(), d.Now(), "wait-resolved-in-chat", "proof", rec.ID)
					reactToProof(cmd.Context(), d, cfg, rec, ResolvedInChatReaction)
					if err := removeIfExists(d.Paths.WaitCancel(rec.ID)); err != nil {
						return err
					}
					_, err := fmt.Fprintln(d.Stdout, "RESOLVED_IN_CHAT")
					return err
				}
				if len(entries) == 0 {
					_, err := fmt.Fprintln(d.Stdout, "NO_FEEDBACK")
					return err
				}
				if err := printReplies(d.Stdout, entries, cfg.ApprovalWords(), "APPROVED"); err != nil {
					return err
				}
				ackReplies(cmd.Context(), d, cfg, rec.Project, entries)
				return inbox.MarkRead(entries, d.Now())
			})
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "a directory inside the repository")
	cmd.Flags().DurationVar(&timeout, "timeout", config.DefaultWait, "how long to wait (default: config wait_timeout)")
	cmd.Flags().BoolVar(&background, "background", false, "running as a background command: wait up to background_wait_timeout (default 115m)")
	cmd.Flags().BoolVar(&cancel, "cancel", false, "stop a running wait for the proof, because the user answered in the agent's chat")
	return cmd
}

// targetProof is the proof named on the command line, else the newest proof of
// the repository containing dir.
func targetProof(ctx context.Context, d Deps, args []string, dir string) (proof.Record, error) {
	if len(args) == 1 {
		rec, err := proof.Load(d.Paths, args[0])
		if errors.Is(err, os.ErrNotExist) {
			return rec, fmt.Errorf("no proof %s", args[0])
		}
		return rec, err
	}
	root, err := project.Root(ctx, d.Runner, dir)
	if err != nil {
		return proof.Record{}, err
	}
	rec, ok, err := proof.Latest(d.Paths, root)
	if err != nil {
		return rec, err
	}
	if !ok {
		return rec, fmt.Errorf("no proof was sent from %s", root)
	}
	return rec, nil
}

// cancelWait asks the `sigillum wait` running for proofID to stop and reports
// whether one was running. With none running it writes nothing.
func cancelWait(d Deps, proofID string) (bool, error) {
	free, err := lockfile.Try(d.Paths.WaitLock(proofID), func() error { return nil })
	if err != nil || free {
		return false, err
	}
	if err := os.WriteFile(d.Paths.WaitCancel(proofID), nil, 0o600); err != nil {
		return false, err
	}
	logfile.Event(d.Paths.Log(), d.Now(), "wait-cancel", "proof", proofID)
	return true, nil
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// pollInbox returns the unread entries once some arrive, collecting until the
// inbox has been quiet for replyQuiet with nothing pending (capped at
// replyCollectMax), or nil when timeout passes first. cancelled is true when
// `sigillum wait --cancel` asked it to stop before any reply arrived.
func pollInbox(ctx context.Context, d Deps, proofID string, timeout time.Duration) (entries []inbox.Entry, cancelled bool, err error) {
	sleep := d.Sleep
	if sleep == nil {
		sleep = realSleep
	}
	deadline := d.Now().Add(timeout)
	extended := false
	for {
		entries, err := inbox.Unread(d.Paths, proofID)
		if err != nil {
			return nil, false, err
		}
		if len(entries) > 0 {
			entries, err := collect(ctx, d, sleep, proofID, len(entries))
			return entries, false, err
		}
		// A reply that arrived first still wins: it is checked above.
		if _, err := os.Stat(d.Paths.WaitCancel(proofID)); err == nil {
			return nil, true, nil
		}
		left := deadline.Sub(d.Now())
		if left <= 0 {
			// A voice reply still being transcribed gets one extension, so a
			// slow transcription cannot turn a reply into NO_FEEDBACK.
			if !extended && inbox.Pending(d.Paths, proofID, d.Now()) > 0 {
				deadline, extended = deadline.Add(replyCollectMax), true
				continue
			}
			return nil, false, nil
		}
		if err := sleep(ctx, min(waitPoll, left)); err != nil {
			return nil, false, err
		}
	}
}

// collect keeps polling after the first reply until the inbox is quiet.
func collect(ctx context.Context, d Deps, sleep func(context.Context, time.Duration) error, proofID string, seen int) ([]inbox.Entry, error) {
	first := d.Now()
	lastChange := first
	for {
		if err := sleep(ctx, waitPoll); err != nil {
			return nil, err
		}
		now := d.Now()
		// Markers before entries: the plugin writes an entry before removing
		// its marker, so with no marker seen first the read below has every entry.
		pending := inbox.Pending(d.Paths, proofID, now)
		entries, err := inbox.Unread(d.Paths, proofID)
		if err != nil {
			return nil, err
		}
		if len(entries) != seen {
			seen, lastChange = len(entries), now
		}
		quiet := now.Sub(lastChange) >= replyQuiet && pending == 0
		if quiet || now.Sub(first) >= replyCollectMax {
			return entries, nil
		}
	}
}

func realSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// printReplies prints approved when every entry approves, otherwise the
// feedback block: FEEDBACK, one line per text (or reaction), one media line per file.
func printReplies(w io.Writer, entries []inbox.Entry, words []string, approved string) error {
	all := true
	for _, e := range entries {
		if inbox.Classify(e, words) != inbox.Approval {
			all = false
			break
		}
	}
	if all {
		_, err := fmt.Fprintln(w, approved)
		return err
	}
	lines := []string{"FEEDBACK"}
	for _, e := range entries {
		switch {
		case e.Text != "":
			lines = append(lines, e.Text)
		case e.Reaction != "":
			lines = append(lines, "reaction: "+e.Reaction)
		}
	}
	for _, e := range entries {
		for _, m := range e.Media {
			lines = append(lines, "media: "+m)
		}
	}
	for _, l := range lines {
		if _, err := fmt.Fprintln(w, l); err != nil {
			return err
		}
	}
	return nil
}
