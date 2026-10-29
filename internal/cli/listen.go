package cli

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/telegramlisten"
)

func newListen(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "listen",
		Short: "Poll Telegram for replies to proofs (telegram backend only; run it as a LaunchAgent with install listener)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(d.Paths)
			if err != nil {
				return err
			}
			l, err := telegramlisten.New(cfg, telegramlisten.Deps{
				Paths: d.Paths, Runner: d.Runner, HTTP: d.HTTP, Getenv: d.Getenv, Now: d.Now, Sleep: d.Sleep,
				Stored: d.wakeLater,
			})
			if err != nil {
				return err
			}
			if err := cfg.Validate(); err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			logfile.Event(d.Paths.Log(), d.Now(), "listen_start", "chat", cfg.Telegram.ChatID)
			return l.Run(ctx)
		},
	}
}
