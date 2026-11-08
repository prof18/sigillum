// Package paths names every on-disk location sigillum uses, derived from HOME.
package paths

import "path/filepath"

// Environment variables that override the default locations.
const (
	EnvConfig   = "SIGILLUM_CONFIG"
	EnvStateDir = "SIGILLUM_STATE_DIR"
)

// Paths holds the absolute locations sigillum reads and writes.
type Paths struct {
	Home, Config, State string
}

// New derives every location from home; env looks up the override variables.
func New(home string, env func(string) string) Paths {
	cfg := env(EnvConfig)
	if cfg == "" {
		cfg = filepath.Join(home, ".config", "sigillum", "config.toml")
	}
	state := env(EnvStateDir)
	if state == "" {
		state = filepath.Join(home, ".local", "state", "sigillum")
	}
	return Paths{Home: home, Config: cfg, State: state}
}

// Proofs holds one JSON record per sent proof.
func (p Paths) Proofs() string { return filepath.Join(p.State, "proofs") }

// Inbox holds the reply entries and media for one proof.
func (p Paths) Inbox(proofID string) string { return filepath.Join(p.State, "inbox", proofID) }

// InboxRoot is the parent of every proof's inbox.
func (p Paths) InboxRoot() string { return filepath.Join(p.State, "inbox") }

// Sessions holds per-agent-session enforcement state.
func (p Paths) Sessions() string { return filepath.Join(p.State, "sessions") }

// Repos holds per-repository enforcement state.
func (p Paths) Repos() string { return filepath.Join(p.State, "repos") }

// Captures is the default output directory for screenshots and recordings.
func (p Paths) Captures() string { return filepath.Join(p.State, "captures") }

// Recordings holds the state of active recordings.
func (p Paths) Recordings() string { return filepath.Join(p.State, "recordings") }

// Memory remembers how each repository was captured.
func (p Paths) Memory() string { return filepath.Join(p.State, "capture-memory.json") }

// Threads maps Telegram thread ids to projects, learned from replies.
func (p Paths) Threads() string { return filepath.Join(p.State, "threads.json") }

// TelegramOffset stores the getUpdates offset of the telegram listener.
func (p Paths) TelegramOffset() string { return filepath.Join(p.State, "telegram-offset") }

// TopicsLock serialises topic creation and the [topics] write-back.
func (p Paths) TopicsLock() string { return filepath.Join(p.State, "topics.lock") }

// Log is sigillum's event log.
func (p Paths) Log() string { return filepath.Join(p.State, "sigillum.log") }

// WaitLock is held by `sigillum wait` while it waits for replies to proofID;
// the file existing means a wait was started for it.
func (p Paths) WaitLock(proofID string) string {
	return filepath.Join(p.State, "waits", proofID+".lock")
}

// WaitCancel is a marker that, when present, tells the `sigillum wait` holding WaitLock(proofID)
// that the user answered in the agent's chat, so it stops waiting.
func (p Paths) WaitCancel(proofID string) string {
	return filepath.Join(p.State, "waits", proofID+".cancel")
}

// WakeLock serialises the `sigillum wake` runs of one proof.
func (p Paths) WakeLock(proofID string) string {
	return filepath.Join(p.State, "waits", proofID+".wake.lock")
}

// WakeLogs holds the output of the agents `sigillum wake` resumed.
func (p Paths) WakeLogs() string { return filepath.Join(p.State, "wake") }
