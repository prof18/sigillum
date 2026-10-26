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
	cmd := &cobra.Command{
		Use:   "skip REASON",
		Short: "Mark the current changes as not visible, so the stop hook lets the agent finish",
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
			logfile.Event(d.Paths.Log(), d.Now(), "skip", "root", root, "fp", fp, "reason", reason)
			_, err = fmt.Fprintf(d.Stdout, "skipped: %s\n", reason)
			return err
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "a directory inside the repository")
	return cmd
}
