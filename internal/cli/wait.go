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
	"github.com/prof18/sigillum/internal/project"
	"github.com/prof18/sigillum/internal/proof"
)

// Polling of `sigillum wait`.
const (
	waitPoll = 2 * time.Second
	// albumSettle is how long wait keeps collecting after the first reply,
	// because an album arrives as several messages.
	albumSettle = 3 * time.Second
)

func newWait(d Deps) *cobra.Command {
	var dir string
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "wait [PROOF_ID]",
		Short: "Wait for the user's reply to a proof and print APPROVED, FEEDBACK or NO_FEEDBACK",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(d.Paths)
			if err != nil {
				return err
			}
			if cfg.Backend == config.BackendExec {
				_, err := fmt.Fprintln(d.Stdout, "NO_REPLY_CHANNEL")
				return err
			}
			if !cmd.Flags().Changed("timeout") {
				if timeout, err = cfg.WaitTimeout(); err != nil {
					return err
				}
			} else if timeout <= 0 {
				return usageError{errors.New("--timeout must be positive")}
			}
			rec, err := targetProof(cmd.Context(), d, args, dir)
			if err != nil {
				return err
			}
			entries, err := pollInbox(cmd.Context(), d, rec.ID, timeout)
			if err != nil {
				return err
			}
			if len(entries) == 0 {
				_, err := fmt.Fprintln(d.Stdout, "NO_FEEDBACK")
				return err
			}
			if err := printReplies(d.Stdout, entries, cfg.ApprovalWords(), "APPROVED"); err != nil {
				return err
			}
			return inbox.MarkRead(entries, d.Now())
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "a directory inside the repository")
	cmd.Flags().DurationVar(&timeout, "timeout", config.DefaultWait, "how long to wait (default: config wait_timeout)")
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

// pollInbox returns the unread entries once some arrive (plus whatever arrives
// during albumSettle), or nil when timeout passes first.
func pollInbox(ctx context.Context, d Deps, proofID string, timeout time.Duration) ([]inbox.Entry, error) {
	sleep := d.Sleep
	if sleep == nil {
		sleep = realSleep
	}
	deadline := d.Now().Add(timeout)
	for {
		entries, err := inbox.Unread(d.Paths, proofID)
		if err != nil {
			return nil, err
		}
		if len(entries) > 0 {
			if err := sleep(ctx, albumSettle); err != nil {
				return nil, err
			}
			return inbox.Unread(d.Paths, proofID)
		}
		left := deadline.Sub(d.Now())
		if left <= 0 {
			return nil, nil
		}
		if err := sleep(ctx, min(waitPoll, left)); err != nil {
			return nil, err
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
