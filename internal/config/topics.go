package config

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/prof18/sigillum/internal/paths"
)

var (
	tableHeader = regexp.MustCompile(`^\s*\[`)
	topicsTable = regexp.MustCompile(`^\s*\[\s*(topics|"topics"|'topics')\s*\]\s*(#.*)?$`)
	bareKey     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// SaveTopic records project → thread id in the [topics] table. Only that
// table's key lines change; every other line and comment stays as written.
func SaveTopic(p paths.Paths, project, threadID string) error {
	data, err := os.ReadFile(p.Config)
	if err != nil {
		return err
	}
	key := project
	if !bareKey.MatchString(key) {
		key = strconv.Quote(key)
	}
	entry := key + " = " + strconv.Quote(threadID)

	text := string(data)
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	start := -1
	for i, l := range lines {
		if topicsTable.MatchString(l) {
			start = i
			break
		}
	}
	if start < 0 {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		return writeAtomic(p.Config, text+"\n[topics]\n"+entry+"\n")
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if tableHeader.MatchString(lines[i]) {
			end = i
			break
		}
	}
	replaced := false
	for i := start + 1; i < end; i++ {
		if lineKey(lines[i]) == project {
			lines[i] = entry
			replaced = true
		}
	}
	if !replaced {
		// Insert after the table's last non-blank line.
		at := end
		for at > start+1 && strings.TrimSpace(lines[at-1]) == "" {
			at--
		}
		lines = append(lines[:at], append([]string{entry}, lines[at:]...)...)
	}
	return writeAtomic(p.Config, strings.Join(lines, "\n")+"\n")
}

// lineKey returns the decoded key of a "key = value" line, or "".
func lineKey(line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return ""
	}
	var m map[string]any
	if _, err := toml.Decode(trimmed, &m); err != nil || len(m) != 1 {
		return ""
	}
	for k := range m {
		return k
	}
	return ""
}

func writeAtomic(path, content string) error {
	// Never replace a working config with one that no longer parses.
	var check map[string]any
	if _, err := toml.Decode(content, &check); err != nil {
		return fmt.Errorf("refusing to write %s: the updated config would not parse: %w", path, err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
