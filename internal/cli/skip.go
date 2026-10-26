package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/gitfp"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/project"
	"github.com/prof18/sigillum/internal/session"
)

func newSkip(d Deps) *cobra.Command {
	var dir string
	var noUI bool
	cmd := &cobra.Command{
		Use:   "skip REASON",
		Short: "Mark the current changes as not visible, so the stop hook lets the agent finish",
		Long: "Mark the current changes as not visible, so the stop hook lets the agent finish.\n" +
			"With --no-ui, also mark the whole repository as having no user interface, so the hooks stop asking for proof there (undo with `sigillum ui on`).",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
				return usageError{errors.New("give one non-empty reason")}
			}
			reason := strings.TrimSpace(args[0])
			root, err := project.Root(cmd.Context(), d.Runner, dir)
			if err != nil {
				return err
			}
			fp, err := gitfp.Compute(cmd.Context(), d.Runner, root)
			if err != nil {
				return err
			}
			if err := session.ClearRepo(d.Paths, root, fp, ""); err != nil {
				return err
			}
			logfile.Event(d.Paths.Log(), d.Now(), "skip", "root", root, "fp", fp, "reason", reason, "no_ui", fmt.Sprint(noUI))
			if noUI {
				if err := session.SetNoUI(d.Paths, root, true, reason); err != nil {
					return err
				}
				_, err = fmt.Fprintf(d.Stdout, "skipped: %s\n%s has no UI: sigillum will not ask for proof here (undo: sigillum ui on)\n", reason, root)
				return err
			}
			_, err = fmt.Fprintf(d.Stdout, "skipped: %s\n", reason)
			return err
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "a directory inside the repository")
	cmd.Flags().BoolVar(&noUI, "no-ui", false, "the repository has no user interface at all: stop asking for proof here")
	return cmd
}
