// Package session stores the enforcement state hooks need: per agent session
// (the baseline fingerprint and the fingerprints already blocked) and per
// repository (the fingerprints cleared by a proof or a skip).
package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/paths"
)

// Bounds on the remembered fingerprints.
const (
	MaxBlocked = 50
	MaxCleared = 20
)

// Session is SESSIONS_DIR/<agent>-<session-id>.json.
type Session struct {
	Agent     string   `json:"agent"`
	SessionID string   `json:"session_id"`
	Root      string   `json:"root"`
	Baseline  string   `json:"baseline"`
	Blocked   []string `json:"blocked"`
}

// Repo is REPOS_DIR/<sha256 of root>.json.
type Repo struct {
	Root        string   `json:"root"`
	Cleared     []string `json:"cleared"`
	LastProofID string   `json:"last_proof_id"`
	// NoUI marks a repository with no user interface at all (a CLI, library
	// or server): the hooks never ask for proof there.
	NoUI       bool   `json:"no_ui,omitempty"`
	NoUIReason string `json:"no_ui_reason,omitempty"`
}

// Block records fp as blocked once, keeping the last MaxBlocked.
func (s *Session) Block(fp string) { s.Blocked = appendCapped(s.Blocked, fp, MaxBlocked) }

// IsBlocked reports whether fp was already blocked in this session.
func (s Session) IsBlocked(fp string) bool { return slices.Contains(s.Blocked, fp) }

// IsCleared reports whether a proof or a skip cleared fp.
func (r Repo) IsCleared(fp string) bool { return slices.Contains(r.Cleared, fp) }

// RepoKey is the hex sha256 of the cleaned root path.
func RepoKey(root string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	return hex.EncodeToString(sum[:])
}

func sessionPath(p paths.Paths, agent, id string) string {
	return filepath.Join(p.Sessions(), safe(agent)+"-"+safe(id)+".json")
}

// safe keeps ids from agents usable as one file name.
func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == '.' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, s)
}

// LoadSession reads a session; ok is false when none was saved.
func LoadSession(p paths.Paths, agent, id string) (s Session, ok bool, err error) {
	ok, err = readJSON(sessionPath(p, agent, id), &s)
	return s, ok, err
}

// SaveSession writes a session atomically.
func SaveSession(p paths.Paths, s Session) error {
	return writeJSON(sessionPath(p, s.Agent, s.SessionID), s)
}

// LockSession holds the session's lock while fn reads and updates it.
func LockSession(p paths.Paths, agent, id string, fn func() error) error {
	return lockfile.With(strings.TrimSuffix(sessionPath(p, agent, id), ".json")+".lock", fn)
}

// RewakeLock is held by the session's `sigillum hook rewake` while it waits
// for late replies, which tells `sigillum wake` the open session takes them.
func RewakeLock(p paths.Paths, agent, id string) string {
	return strings.TrimSuffix(sessionPath(p, agent, id), ".json") + ".rewake.lock"
}

// RewakeOwner names the session's newest `sigillum hook rewake`; an older one
// that finds another name there stops.
func RewakeOwner(p paths.Paths, agent, id string) string {
	return strings.TrimSuffix(sessionPath(p, agent, id), ".json") + ".rewake.owner"
}

func repoPath(p paths.Paths, root string) string {
	return filepath.Join(p.Repos(), RepoKey(root)+".json")
}

// LoadRepo reads a repository's state; a missing file is an empty state.
func LoadRepo(p paths.Paths, root string) (Repo, error) {
	r := Repo{Root: filepath.Clean(root)}
	_, err := readJSON(repoPath(p, root), &r)
	return r, err
}

// ClearRepo marks fp as cleared for root, keeping the last MaxCleared, and
// records proofID when it is not empty. The lock keeps concurrent sends and
// skips from losing each other's entries.
func ClearRepo(p paths.Paths, root, fp, proofID string) error {
	path := repoPath(p, root)
	return lockfile.With(strings.TrimSuffix(path, ".json")+".lock", func() error {
		r, err := LoadRepo(p, root)
		if err != nil {
			return err
		}
		if !r.IsCleared(fp) {
			r.Cleared = appendCapped(r.Cleared, fp, MaxCleared)
		}
		if proofID != "" {
			r.LastProofID = proofID
		}
		return writeJSON(path, r)
	})
}

// SetNoUI marks root as having no user interface (noUI true, with a reason),
// or as having one again.
func SetNoUI(p paths.Paths, root string, noUI bool, reason string) error {
	path := repoPath(p, root)
	return lockfile.With(strings.TrimSuffix(path, ".json")+".lock", func() error {
		r, err := LoadRepo(p, root)
		if err != nil {
			return err
		}
		r.NoUI, r.NoUIReason = noUI, ""
		if noUI {
			r.NoUIReason = reason
		}
		return writeJSON(path, r)
	})
}

func appendCapped(list []string, v string, maxLen int) []string {
	list = append(list, v)
	if len(list) > maxLen {
		list = slices.Clone(list[len(list)-maxLen:])
	}
	return list
}

func readJSON(path string, v any) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(data, v)
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
