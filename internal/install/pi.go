package install

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/prof18/sigillum"
)

func piExtensionPath(e Env) string {
	return filepath.Join(e.Paths.Home, ".pi", "agent", "extensions", "sigillum.ts")
}

// Pi writes the Pi extension, pointed at e.Bin, and the skill to
// ~/.agents/skills, which Pi reads.
func Pi(e Env) error {
	path := piExtensionPath(e)
	if err := checkOwned(map[string][]byte{path: piMarker, skillPath(e): skillMarker}); err != nil {
		return err
	}
	// The placeholder sits in a double-quoted string; a JSON string is a valid
	// JavaScript literal for any path.
	literal, err := json.Marshal(e.Bin)
	if err != nil {
		return err
	}
	ext := bytes.ReplaceAll(sigillum.PiExtension, []byte(`"`+sigillum.PiBinPlaceholder+`"`), literal)
	if err := writeFile(path, ext); err != nil {
		return err
	}
	e.printf("wrote %s\n", path)
	return writeSkill(e)
}

// UninstallPi removes the extension, and the shared skill unless Codex still
// uses it.
func UninstallPi(e Env) error {
	path := piExtensionPath(e)
	removed, err := removeOwned(e, path, piMarker)
	if err != nil {
		return err
	}
	if removed {
		e.printf("removed %s\n", path)
	}
	if !CodexInstalled(e) {
		return removeSkill(e)
	}
	return nil
}

// PiInstalled reports whether the Pi extension is present.
func PiInstalled(e Env) bool {
	f, err := foreign(piExtensionPath(e), piMarker)
	if err != nil || f {
		return false
	}
	_, err = os.Stat(piExtensionPath(e))
	return err == nil
}
