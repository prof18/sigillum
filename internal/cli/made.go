package cli

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/paths"
)

// madeMax caps the list of files `sigillum capture` and `sigillum record` made.
const madeMax = 500

func madePath(p paths.Paths) string { return filepath.Join(p.State, "captures-made.txt") }

// markMade records a file made by capture or record, so `send --agent` also
// accepts captures saved with --out outside the captures directory.
func markMade(p paths.Paths, file string) error {
	abs, err := absResolved(file)
	if err != nil {
		return err
	}
	path := madePath(p)
	return lockfile.With(path+".lock", func() error {
		list := readMade(path)
		list = append(slices.DeleteFunc(list, func(s string) bool { return s == abs }), abs)
		if len(list) > madeMax {
			list = list[len(list)-madeMax:]
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(strings.Join(list, "\n")+"\n"), 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	})
}

func wasMade(p paths.Paths, abs string) bool {
	return slices.Contains(readMade(madePath(p)), abs)
}

func readMade(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var list []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			list = append(list, line)
		}
	}
	return list
}

// absResolved makes path absolute and resolves symlinks when it exists.
func absResolved(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	return abs, nil
}
