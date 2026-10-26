package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/install"
)

func newInstall(d Deps) *cobra.Command {
	cmd := &cobra.Command{Use: "install", Short: "Wire sigillum into an agent (claude, codex, pi), Hermes, or the telegram listener", RunE: unknownAgent}
	var source string
	claude := &cobra.Command{
		Use:   "claude",
		Short: "Add the sigillum marketplace and install its Claude Code plugin",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return install.Claude(installEnv(d), source)
		},
	}
	claude.Flags().StringVar(&source, "source", install.DefaultClaudeSource, "marketplace source: owner/repo, URL or local path")
	cmd.AddCommand(claude,
		agentCommand("codex", "Merge the sigillum hooks into ~/.codex/hooks.json and write the skill", d, install.Codex),
		agentCommand("pi", "Write the sigillum Pi extension and the skill", d, install.Pi),
		hermesCommand("Copy the sigillum-inbox plugin into ~/.hermes/plugins and enable it", d, install.Hermes),
		agentCommand("listener", "Write the LaunchAgent that runs sigillum listen (telegram backend)", d, install.Listener),
	)
	return cmd
}

func newUninstall(d Deps) *cobra.Command {
	cmd := &cobra.Command{Use: "uninstall", Short: "Remove sigillum from an agent (claude, codex, pi), Hermes, or the telegram listener", RunE: unknownAgent}
	cmd.AddCommand(
		agentCommand("claude", "Uninstall the Claude Code plugin and remove its marketplace", d, install.UninstallClaude),
		agentCommand("codex", "Remove the sigillum hooks from ~/.codex/hooks.json", d, install.UninstallCodex),
		agentCommand("pi", "Remove the sigillum Pi extension", d, install.UninstallPi),
		hermesCommand("Disable the sigillum-inbox Hermes plugin and remove it", d, install.UninstallHermes),
		agentCommand("listener", "Remove the sigillum listen LaunchAgent", d, install.UninstallListener),
	)
	return cmd
}

// unknownAgent runs only when no agent subcommand matched; without it cobra
// prints help and exits 0.
func unknownAgent(_ *cobra.Command, args []string) error {
	if len(args) == 0 {
		return usageError{errors.New("give a target: claude, codex, pi, hermes or listener")}
	}
	return usageError{fmt.Errorf("unknown target %q: use claude, codex, pi, hermes or listener", args[0])}
}

func agentCommand(agent, short string, d Deps, fn func(install.Env) error) *cobra.Command {
	return &cobra.Command{
		Use:   agent,
		Short: short,
		Args:  cobra.NoArgs,
		RunE:  func(*cobra.Command, []string) error { return fn(installEnv(d)) },
	}
}

// hermesCommand runs fn with the hermes CLI from the config (hermes.bin).
func hermesCommand(short string, d Deps, fn func(install.Env, string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "hermes",
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := config.Load(d.Paths)
			if err != nil {
				return err
			}
			return fn(installEnv(d), cfg.Hermes.Bin)
		},
	}
}

func installEnv(d Deps) install.Env {
	bin := d.Exe
	if bin == "" {
		// Not symlink-resolved: Homebrew upgrades keep /opt/homebrew/bin/sigillum.
		bin, _ = os.Executable()
	}
	return install.Env{Paths: d.Paths, Runner: d.Runner, Bin: bin, Out: d.Stdout}
}
