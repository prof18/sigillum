package install

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/prof18/sigillum"
)

// HermesPlugin is the name of the Hermes plugin that routes proof replies.
const HermesPlugin = "sigillum-inbox"

func hermesPluginDir(e Env) string {
	return filepath.Join(e.Paths.Home, ".hermes", "plugins", HermesPlugin)
}

// Hermes copies the embedded plugin, pointed at e.Bin, into ~/.hermes/plugins
// and enables it with the hermes CLI at bin.
func Hermes(e Env, bin string) error {
	dir := hermesPluginDir(e)
	// The placeholder sits in a double-quoted string; a JSON string is a valid
	// Python literal for any path.
	literal, err := json.Marshal(e.Bin)
	if err != nil {
		return err
	}
	code := bytes.ReplaceAll(sigillum.HermesPluginInit, []byte(`"`+sigillum.PiBinPlaceholder+`"`), literal)
	for name, data := range map[string][]byte{"plugin.yaml": sigillum.HermesPluginYAML, "__init__.py": code} {
		if err := writeFile(filepath.Join(dir, name), data); err != nil {
			return err
		}
	}
	e.printf("wrote %s\n", dir)
	if err := e.hermes(bin, "enable"); err != nil {
		return err
	}
	e.printf("Restart the Hermes gateway to load the plugin.\n")
	return nil
}

// UninstallHermes disables the plugin and removes its directory.
func UninstallHermes(e Env, bin string) error {
	if err := e.hermes(bin, "disable"); err != nil {
		return err
	}
	dir := hermesPluginDir(e)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	e.printf("removed %s\n", dir)
	return nil
}

func (e Env) hermes(bin, action string) error {
	args := []string{"plugins", action, HermesPlugin}
	if _, stderr, err := e.Runner.Run(context.Background(), nil, "", bin, args...); err != nil {
		return fmt.Errorf("%s %s: %w: %s", bin, strings.Join(args, " "), err, strings.TrimSpace(string(stderr)))
	}
	e.printf("ran %s %s\n", bin, strings.Join(args, " "))
	return nil
}
