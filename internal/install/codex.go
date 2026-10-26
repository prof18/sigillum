package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// hookTimeout is the agents' per-hook timeout in seconds.
const hookTimeout = 15

// ownsHook reports whether a hook command runs sigillum, with the binary
// path bare or shell-quoted.
func ownsHook(cmd string) bool {
	return strings.Contains(cmd, "sigillum hook ") || strings.Contains(cmd, "sigillum' hook ")
}

func codexHooksPath(e Env) string { return filepath.Join(e.Paths.Home, ".codex", "hooks.json") }

// Codex merges sigillum's SessionStart and Stop hooks into
// ~/.codex/hooks.json, keeping every other hook, and writes the skill.
func Codex(e Env) error {
	path := codexHooksPath(e)
	if err := checkOwned(map[string][]byte{skillPath(e): skillMarker}); err != nil {
		return err
	}
	doc, raw, err := readHooks(path)
	if err != nil {
		return err
	}
	if raw != nil {
		if err := writeFile(path+".sigillum-backup", raw); err != nil {
			return err
		}
	}
	hooks := removeOurs(doc)
	bin := shellQuote(e.Bin)
	for event, sub := range map[string]string{"SessionStart": "session-start", "Stop": "stop"} {
		group := map[string]any{"hooks": []any{map[string]any{
			"type": "command", "command": bin + " hook " + sub + " --agent codex", "timeout": hookTimeout,
		}}}
		groups, _ := hooks[event].([]any)
		hooks[event] = append(groups, group)
	}
	if err := writeHooks(path, doc); err != nil {
		return err
	}
	e.printf("wrote %s\n", path)
	if err := writeSkill(e); err != nil {
		return err
	}
	e.printf("Run /hooks in Codex once to review and trust the sigillum hooks.\n")
	return nil
}

// UninstallCodex removes exactly sigillum's hooks, and the shared skill unless
// Pi still uses it.
func UninstallCodex(e Env) error {
	path := codexHooksPath(e)
	doc, raw, err := readHooks(path)
	if err != nil {
		return err
	}
	if raw != nil {
		removeOurs(doc)
		if err := writeHooks(path, doc); err != nil {
			return err
		}
		e.printf("removed the sigillum hooks from %s\n", path)
	}
	if !PiInstalled(e) {
		return removeSkill(e)
	}
	return nil
}

// CodexInstalled reports whether ~/.codex/hooks.json runs sigillum.
func CodexInstalled(e Env) bool {
	doc, raw, err := readHooks(codexHooksPath(e))
	if err != nil || raw == nil {
		return false
	}
	hooks, _ := doc["hooks"].(map[string]any)
	for _, v := range hooks {
		groups, _ := v.([]any)
		for _, g := range groups {
			group, _ := g.(map[string]any)
			list, _ := group["hooks"].([]any)
			for _, h := range list {
				if hook, ok := h.(map[string]any); ok {
					if cmd, _ := hook["command"].(string); ownsHook(cmd) {
						return true
					}
				}
			}
		}
	}
	return false
}

// readHooks returns the parsed file (an empty document when it does not exist)
// and its raw bytes (nil when it does not exist).
func readHooks(path string) (map[string]any, []byte, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	doc := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, nil, fmt.Errorf("parse %s: %w", path, err)
		}
	}
	return doc, raw, nil
}

// removeOurs drops every hook whose command runs sigillum, then the groups and
// events that held only those, and returns the "hooks" object.
func removeOurs(doc map[string]any) map[string]any {
	hooks, ok := doc["hooks"].(map[string]any)
	if !ok {
		hooks = map[string]any{}
		doc["hooks"] = hooks
	}
	for event, v := range hooks {
		groups, ok := v.([]any)
		if !ok {
			continue
		}
		var kept []any
		for _, g := range groups {
			group, ok := g.(map[string]any)
			list, isList := group["hooks"].([]any)
			if !ok || !isList {
				kept = append(kept, g)
				continue
			}
			var mine int
			var rest []any
			for _, h := range list {
				if hook, ok := h.(map[string]any); ok {
					if cmd, _ := hook["command"].(string); ownsHook(cmd) {
						mine++
						continue
					}
				}
				rest = append(rest, h)
			}
			if mine > 0 && len(rest) == 0 {
				continue
			}
			if mine > 0 {
				group["hooks"] = rest
			}
			kept = append(kept, group)
		}
		if len(kept) == 0 {
			if len(groups) > 0 {
				delete(hooks, event)
			}
			continue
		}
		hooks[event] = kept
	}
	return hooks
}

func writeHooks(path string, doc map[string]any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}
	// Write through a symlink (dotfile managers) instead of replacing it.
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	return writeFile(path, buf.Bytes())
}

// shellQuote quotes s for the shell Codex runs hook commands in.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._-+@:") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
