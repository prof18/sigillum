package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// unattendedSession reports the scheduled task behind this session, when the
// hook is running inside one.
//
// A Claude Code scheduled task is unattended automation: triage runs that
// nobody is watching. There is no one to look at a proof, answer a reply on
// Telegram, or be woken up, so every sigillum hook there is pure overhead --
// and the rewake listener would hold the session for its whole life waiting
// for a reply that cannot come.
//
// The desktop app sets CLAUDE_CODE_HOST_SCHEDULED_RUN=1 in the environment of
// a scheduled run, which the CLI and so every hook inherits. That flag decides
// on its own: the app rewrites its session record while the hooks start, so a
// read of the record can come back half-written, and treating that as
// attended left the rewake listener running, which held the scheduled session
// before its first turn until the app killed it as unresponsive.
//
// The record, named by CLAUDE_CODE_HOST_SESSION_ID, only names the task for
// the log, and remains the detection for app builds without the flag. An
// interactive session has a record too, but without a scheduledTaskId.
func unattendedSession() (string, bool) {
	scheduled := os.Getenv("CLAUDE_CODE_HOST_SCHEDULED_RUN") == "1"
	task := scheduledTaskID(os.Getenv("CLAUDE_CODE_HOST_SESSION_ID"))
	switch {
	case task != "":
		return task, true
	case scheduled:
		return "scheduled", true
	default:
		return "", false
	}
}

// scheduledTaskID returns the scheduled task named in the app's record for a
// host session, or "" when there is none or the record cannot be read.
func scheduledTaskID(id string) string {
	if id == "" {
		return ""
	}
	data, ok := hostSessionRecord(id)
	if !ok {
		return ""
	}
	var record struct {
		ScheduledTaskID string `json:"scheduledTaskId"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return ""
	}
	return record.ScheduledTaskID
}

// hostSessionRecord reads the desktop app's record for a host session id. The
// account and organization ids are in the environment, which gives the exact
// path; the glob is the fallback for when they are not.
func hostSessionRecord(id string) ([]byte, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, false
	}
	base := filepath.Join(home, "Library", "Application Support", "Claude", "claude-code-sessions")
	account := os.Getenv("CLAUDE_CODE_ACCOUNT_UUID")
	org := os.Getenv("CLAUDE_CODE_ORGANIZATION_UUID")
	if account != "" && org != "" {
		if data, err := os.ReadFile(filepath.Join(base, account, org, id+".json")); err == nil {
			return data, true
		}
	}
	matches, err := filepath.Glob(filepath.Join(base, "*", "*", id+".json"))
	if err != nil || len(matches) == 0 {
		return nil, false
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		return nil, false
	}
	return data, true
}
