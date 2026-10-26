package install

import (
	"context"
	"fmt"
	"strings"
)

// DefaultClaudeSource is the marketplace source once the repository is public.
const DefaultClaudeSource = "prof18/sigillum"

const claudePlugin = "sigillum@sigillum"

// Claude adds the sigillum marketplace and installs its plugin for the
// user. The plugin's hooks call sigillum by name.
func Claude(e Env, source string) error {
	if source == "" {
		source = DefaultClaudeSource
	}
	return e.claude(
		[]string{"plugin", "marketplace", "add", source},
		[]string{"plugin", "install", claudePlugin, "--scope", "user"},
	)
}

// UninstallClaude removes the plugin and its marketplace.
func UninstallClaude(e Env) error {
	return e.claude(
		[]string{"plugin", "uninstall", claudePlugin, "--scope", "user"},
		[]string{"plugin", "marketplace", "remove", "sigillum"},
	)
}

func (e Env) claude(argvs ...[]string) error {
	for _, args := range argvs {
		if _, stderr, err := e.Runner.Run(context.Background(), nil, "", "claude", args...); err != nil {
			return fmt.Errorf("claude %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(stderr)))
		}
		e.printf("ran claude %s\n", strings.Join(args, " "))
	}
	return nil
}
