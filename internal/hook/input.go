package hook

import (
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
)

// Payload is the JSON Claude Code and Codex pass on a hook's stdin (field
// names verified in spike T1.4). Pi passes nothing and uses flags.
type Payload struct {
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	CWD            string `json:"cwd"`
	StopHookActive bool   `json:"stop_hook_active"`
}

// Parse reads a payload; empty input is an empty payload.
func Parse(r io.Reader) (Payload, error) {
	var p Payload
	if r == nil {
		return p, nil
	}
	data, err := io.ReadAll(r)
	if err != nil || strings.TrimSpace(string(data)) == "" {
		return p, err
	}
	return p, json.Unmarshal(data, &p)
}

// ID is the session id, else the transcript file name without extension,
// else "unknown".
func (p Payload) ID() string {
	if p.SessionID != "" {
		return p.SessionID
	}
	if p.TranscriptPath != "" {
		base := filepath.Base(p.TranscriptPath)
		return strings.TrimSuffix(base, filepath.Ext(base))
	}
	return "unknown"
}
