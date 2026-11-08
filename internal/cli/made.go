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

// made is one line of the made list: "<platform>\t<abs path>". Lines written
// before platforms were recorded hold only the path.
type made struct{ platform, path string }

func (m made) line() string {
	if m.platform == "" {
		return m.path
	}
	return m.platform + "\t" + m.path
}

// markMade records a file made by capture or record on platform, so `send
// --agent` also accepts captures saved with --out outside the captures
// directory and knows which platform they show.
func markMade(p paths.Paths, platform, file string) error {
	abs, err := absResolved(file)
	if err != nil {
		return err
	}
	path := madePath(p)
	return lockfile.With(path+".lock", func() error {
		list := readMade(path)
		list = append(slices.DeleteFunc(list, func(m made) bool { return m.path == abs }), made{platform, abs})
		if len(list) > madeMax {
			list = list[len(list)-madeMax:]
		}
		var b strings.Builder
		for _, m := range list {
			b.WriteString(m.line() + "\n")
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	})
}

// lookupMade reports whether capture or record made abs, and on which platform
// ("" when not recorded).
func lookupMade(p paths.Paths, abs string) (platform string, ok bool) {
	for _, m := range readMade(madePath(p)) {
		if m.path == abs {
			return m.platform, true
		}
	}
	return "", false
}

func wasMade(p paths.Paths, abs string) bool {
	_, ok := lookupMade(p, abs)
	return ok
}

func readMade(path string) []made {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var list []made
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if platform, file, ok := strings.Cut(line, "\t"); ok {
			list = append(list, made{platform, file})
		} else {
			list = append(list, made{path: line})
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
