package install

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/prof18/sigillum/internal/paths"
)

// ListenerLabel is the launchd label of `sigillum listen`.
const ListenerLabel = "com.prof18.sigillum.listen"

func listenerPlist(e Env) string {
	return filepath.Join(e.Paths.Home, "Library", "LaunchAgents", ListenerLabel+".plist")
}

// Listener writes a LaunchAgent that keeps `sigillum listen` running and
// prints the launchctl line to load it; it never runs launchctl itself.
func Listener(e Env) error {
	log := filepath.Join(e.Paths.State, "listen.log")
	str := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s)) // writes to a buffer: cannot fail
		return "<string>" + b.String() + "</string>"
	}
	// The config and state paths go in explicitly, so overrides used at
	// install time ($SIGILLUM_CONFIG, $SIGILLUM_STATE_DIR) hold for launchd too.
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	%s
	<key>ProgramArguments</key>
	<array>
		%s
		<string>listen</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>%s</key>
		%s
		<key>%s</key>
		%s
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>StandardOutPath</key>
	%s
	<key>StandardErrorPath</key>
	%s
</dict>
</plist>
`, str(ListenerLabel), str(e.Bin), paths.EnvConfig, str(e.Paths.Config), paths.EnvStateDir, str(e.Paths.State), str(log), str(log))
	// launchd opens the log before starting sigillum, so its directory must exist.
	if err := os.MkdirAll(e.Paths.State, 0o700); err != nil {
		return err
	}
	path := listenerPlist(e)
	if err := writeFile(path, []byte(plist)); err != nil {
		return err
	}
	e.printf("wrote %s\nLoad it with:\n  launchctl bootstrap gui/%d %s\n", path, os.Getuid(), path)
	return nil
}

// UninstallListener prints the launchctl line that stops the agent (the label
// form works after the plist is gone) and removes the plist.
func UninstallListener(e Env) error {
	path := listenerPlist(e)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		e.printf("listener not installed\n")
		return nil
	}
	e.printf("Stop it with:\n  launchctl bootout gui/%d/%s\n", os.Getuid(), ListenerLabel)
	if err := os.Remove(path); err != nil {
		return err
	}
	e.printf("removed %s\n", path)
	return nil
}
