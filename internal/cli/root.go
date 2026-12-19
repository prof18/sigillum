// Package cli is sigillum's cobra command tree.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/capture"
	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/paths"
	"github.com/prof18/sigillum/internal/transport"
)

// Exit codes.
const (
	ExitOK    = 0
	ExitErr   = 1
	ExitUsage = 2
)

// version is set at build time with -ldflags "-X github.com/prof18/sigillum/internal/cli.version=…".
var version = "dev"

// Deps is everything a command touches outside the process, so tests can replace it.
type Deps struct {
	Paths  paths.Paths
	Runner execx.Runner
	Stdout io.Writer
	Stderr io.Writer
	Stdin  io.Reader
	Now    func() time.Time
	// Sleep waits between inbox polls; nil means a real timer.
	Sleep  func(context.Context, time.Duration) error
	HTTP   *http.Client
	Getenv func(string) string
	// Exe is the sigillum binary that record start launches; empty means this one.
	Exe string
	// Start starts platform recorders; nil means real processes.
	Start capture.StartFunc
	// Detach starts `sigillum wake` in the background; nil means execx.Detach.
	Detach func(name string, args ...string) error
	// Getppid and Alive let `sigillum hook rewake` notice its agent exited;
	// nil means os.Getppid and a signal 0 probe.
	Getppid func() int
	Alive   func(pid int) bool
	// NewSender overrides the backend sender in tests.
	NewSender func(cfg config.Config, project string) (transport.Sender, error)
}

// usageError marks errors that should exit with ExitUsage.
type usageError struct{ error }

// NewRoot builds the command tree.
func NewRoot(d Deps) *cobra.Command {
	root := &cobra.Command{
		Use:           "sigillum",
		Short:         "Send visual proof of agent UI work to a Telegram topic, the Plannotator Inbox or the agent's chat, and read the replies",
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetOut(d.Stdout)
	root.SetErr(d.Stderr)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	// Housekeeping on every run; it must never fail a command.
	root.PersistentPreRun = func(*cobra.Command, []string) {
		if err := inbox.Prune(d.Paths, d.Now()); err != nil {
			logfile.Event(d.Paths.Log(), d.Now(), "prune_error", "err", err.Error())
		}
	}
	root.AddCommand(newVersion(d), newSend(d), newReview(d), newCapture(d), newRecord(d), newHook(d), newSkip(d), newUI(d), newWait(d), newWake(d), newInbox(d), newListen(d), newInstall(d), newUninstall(d))
	return root
}

// Execute runs the command line and returns the exit code.
func Execute(d Deps, args []string) int {
	root := NewRoot(d)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	if err == nil {
		return ExitOK
	}
	var re rewakeExit
	if errors.As(err, &re) {
		_, _ = fmt.Fprint(d.Stderr, re.prompt)
		return ExitRewake
	}
	_, _ = fmt.Fprintf(d.Stderr, "sigillum: %v\n", err)
	var ue usageError
	if errors.As(err, &ue) || strings.HasPrefix(err.Error(), "unknown command") {
		return ExitUsage
	}
	return ExitErr
}

func newVersion(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			_, err := fmt.Fprintf(d.Stdout, "sigillum %s\n", version)
			return err
		},
	}
}
