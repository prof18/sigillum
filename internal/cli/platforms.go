package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/prof18/sigillum/internal/paths"
)

// platformName is a platform as agents name it: lowercase, no spaces.
var platformName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// sendFile is one FILE argument of send: its path and the platform it shows.
type sendFile struct{ path, platform string }

// parsePlatforms splits the --platforms list, lowercased and deduplicated.
func parsePlatforms(list string) ([]string, error) {
	var out []string
	for p := range strings.SplitSeq(list, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if !platformName.MatchString(p) {
			return nil, fmt.Errorf("--platforms: %q is not a platform name (lowercase letters, digits, - and _)", p)
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// parseSendFiles reads FILE arguments. "<platform>=<path>" labels the platform
// a file shows; an argument that names an existing file is never split.
func parseSendFiles(args []string) []sendFile {
	files := make([]sendFile, 0, len(args))
	for _, a := range args {
		if label, path, ok := strings.Cut(a, "="); ok && platformName.MatchString(label) {
			if _, err := os.Stat(a); err != nil {
				files = append(files, sendFile{path: path, platform: label})
				continue
			}
		}
		files = append(files, sendFile{path: a})
	}
	return files
}

// knownPlatform fills in the platform of an unlabelled file that `sigillum
// capture` or `sigillum record` made: from its name in the captures
// directory, or from the made list for --out paths.
func knownPlatform(p paths.Paths, f sendFile) string {
	if f.platform != "" {
		return f.platform
	}
	abs, err := absResolved(f.path)
	if err != nil {
		return ""
	}
	if dir, err := absResolved(p.Captures()); err == nil && filepath.Dir(abs) == dir {
		if prefix, _, ok := strings.Cut(filepath.Base(abs), "-"); ok && validPlatform(prefix) {
			return prefix
		}
	}
	platform, _ := lookupMade(p, abs)
	return platform
}

// requireCoverage makes an agent show every platform its change affects: each
// declared platform needs at least one file showing it. With a single declared
// platform, files of unknown platform count as showing it.
func requireCoverage(p paths.Paths, declared []string, files []sendFile) error {
	if len(declared) == 0 {
		return usageError{fmt.Errorf("--platforms is required: list every platform this change affects (for example --platforms android,ios,desktop), " +
			"and send a capture of each one in this send")}
	}
	shown := map[string]bool{}
	var unknown []string
	for _, f := range files {
		if platform := knownPlatform(p, f); platform != "" {
			shown[strings.ToLower(platform)] = true
		} else {
			unknown = append(unknown, f.path)
		}
	}
	if len(declared) == 1 && len(unknown) > 0 {
		shown[declared[0]] = true
	}
	var missing []string
	for _, d := range declared {
		if !shown[d] {
			missing = append(missing, d)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	msg := fmt.Sprintf("this change affects %s but no capture shows %s: capture every affected platform and pass all the files to one send",
		strings.Join(declared, ", "), strings.Join(missing, ", "))
	if len(unknown) > 0 {
		msg += fmt.Sprintf("; sigillum cannot tell which platform %s shows, so label each such file as <platform>=<file>", strings.Join(unknown, ", "))
	} else {
		msg += "; label a file as <platform>=<file> when sigillum's name for its platform differs from yours"
	}
	return usageError{fmt.Errorf("%s", msg)}
}
