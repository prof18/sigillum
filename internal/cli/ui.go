package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/project"
	"github.com/prof18/sigillum/internal/session"
)

func newUI(d Deps) *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "ui [on | off REASON]",
		Short: "Show or set whether this repository has a user interface (no UI: the hooks never ask for proof)",
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := project.Root(cmd.Context(), d.Runner, dir)
			if err != nil {
				return err
			}
			switch {
			case len(args) == 0:
				repo, err := session.LoadRepo(d.Paths, root)
				if err != nil {
					return err
				}
				if repo.NoUI {
					_, err = fmt.Fprintf(d.Stdout, "%s: no UI (%s); sigillum does not ask for proof here\n", root, repo.NoUIReason)
				} else {
					_, err = fmt.Fprintf(d.Stdout, "%s: has a UI; sigillum asks for proof of visible changes\n", root)
				}
				return err
			case args[0] == "on" && len(args) == 1:
				if err := session.SetNoUI(d.Paths, root, false, ""); err != nil {
					return err
				}
				logfile.Event(d.Paths.Log(), d.Now(), "ui-on", "root", root)
				_, err = fmt.Fprintf(d.Stdout, "%s: has a UI; sigillum asks for proof again\n", root)
				return err
			case args[0] == "off" && len(args) == 2 && strings.TrimSpace(args[1]) != "":
				reason := strings.TrimSpace(args[1])
				if err := session.SetNoUI(d.Paths, root, true, reason); err != nil {
					return err
				}
				logfile.Event(d.Paths.Log(), d.Now(), "ui-off", "root", root, "reason", reason)
				_, err = fmt.Fprintf(d.Stdout, "%s: no UI (%s); sigillum will not ask for proof here\n", root, reason)
				return err
			default:
				return usageError{errors.New("use `sigillum ui`, `sigillum ui on` or `sigillum ui off \"<reason>\"`")}
			}
		},
	}
	cmd.Flags().StringVar(&dir, "dir", ".", "a directory inside the repository")
	return cmd
}
