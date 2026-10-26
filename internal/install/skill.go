// Package install wires sigillum into Claude Code, Codex and Pi, and removes it
// again without touching anything it did not write.
package install

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/prof18/sigillum"
	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/paths"
)

// Env is what an install touches.
type Env struct {
	Paths  paths.Paths
	Runner execx.Runner
	// Bin is the absolute path hooks call; symlinks stay unresolved so a
	// Homebrew upgrade keeps working through /opt/homebrew/bin.
	Bin string
	Out io.Writer
}

// skillDir is the Agent Skills user directory, read by Codex and Pi alike.
func skillDir(e Env) string { return filepath.Join(e.Paths.Home, ".agents", "skills", "sigillum") }

func skillPath(e Env) string { return filepath.Join(skillDir(e), "SKILL.md") }

// Markers that identify files sigillum wrote, so installs replace and
// uninstalls delete only those.
var (
	skillMarker = []byte("\nname: sigillum\n")
	piMarker    = []byte(`customType: "sigillum"`)
)

// foreign reports whether path exists without marker, i.e. was not written by
// sigillum.
func foreign(path string, marker []byte) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !bytes.Contains(data, marker), nil
}

// checkOwned fails before anything is written when a target holds someone
// else's file.
func checkOwned(targets map[string][]byte) error {
	for path, marker := range targets {
		f, err := foreign(path, marker)
		if err != nil {
			return err
		}
		if f {
			return fmt.Errorf("%s exists and was not written by sigillum; move it away first", path)
		}
	}
	return nil
}

// removeOwned deletes path only when sigillum wrote it.
func removeOwned(e Env, path string, marker []byte) (bool, error) {
	f, err := foreign(path, marker)
	if err != nil {
		return false, err
	}
	if f {
		e.printf("left %s: not written by sigillum\n", path)
		return false, nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return true, nil
}

func writeSkill(e Env) error {
	path := skillPath(e)
	if err := writeFile(path, sigillum.Skill); err != nil {
		return err
	}
	e.printf("wrote %s\n", path)
	return nil
}

// removeSkill deletes the skill file and its directory when nothing else is in it.
func removeSkill(e Env) error {
	path := skillPath(e)
	removed, err := removeOwned(e, path, skillMarker)
	if err != nil || !removed {
		return err
	}
	if err := os.Remove(skillDir(e)); err != nil && !errors.Is(err, os.ErrNotExist) && !isNotEmpty(err) {
		return err
	}
	e.printf("removed %s\n", path)
	return nil
}

func isNotEmpty(err error) bool { return strings.Contains(err.Error(), "directory not empty") }

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (e Env) printf(format string, args ...any) {
	if e.Out != nil {
		_, _ = fmt.Fprintf(e.Out, format, args...)
	}
}
