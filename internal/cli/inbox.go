package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/project"
	"github.com/prof18/sigillum/internal/proof"
)

func newInbox(d Deps) *cobra.Command {
	var dir string
	var peek bool
	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "Print the unread replies to every proof of this repository",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(d.Paths)
			if err != nil {
				return err
			}
			root, err := project.Root(cmd.Context(), d.Runner, dir)
			if err != nil {
				return err
			}
			recs, err := proof.List(d.Paths)
			if err != nil {
				return err
			}
			printed := false
			for _, rec := range recs {
				if rec.RepoRoot != root {
					continue
				}
				entries, err := inbox.Unread(d.Paths, rec.ID)
				if err != nil {
					return err
				}
				if len(entries) == 0 {
					continue
				}
				printed = true
				if _, err := fmt.Fprintf(d.Stdout, "proof %s — %s\n", rec.ID, rec.Summary); err != nil {
					return err
				}
				for _, e := range entries {
					if err := printReplies(d.Stdout, []inbox.Entry{e}, cfg.ApprovalWords(), "approved"); err != nil {
						return err
					}
				}
				if !peek {
					if err := inbox.MarkRead(entries, d.Now()); err != nil {
						return err
					}
				}
			}
			if !printed {
				_, err := fmt.Fprintln(d.Stdout, "no unread feedback")
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "a directory inside the repository")
	cmd.Flags().BoolVar(&peek, "peek", false, "do not mark the replies read")
	return cmd
}
