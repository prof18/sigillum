// Package proof stores one record per proof sent.
package proof

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/prof18/sigillum/internal/paths"
)

// Record is the JSON stored in PROOFS_DIR/<id>.json.
type Record struct {
	ID        string `json:"id"`
	Project   string `json:"project"`
	RepoRoot  string `json:"repo_root"`
	Branch    string `json:"branch"`
	SHA       string `json:"sha"`
	Dirty     bool   `json:"dirty"`
	BuiltAt   string `json:"built_at"`
	Agent     string `json:"agent"`
	SessionID string `json:"session_id"`
	Summary   string `json:"summary"`
	// Platforms lists the platforms the sender said the change affects.
	Platforms  []string  `json:"platforms,omitempty"`
	Files      []string  `json:"files"`
	Backend    string    `json:"backend"`
	ChatID     string    `json:"chat_id"`
	ThreadID   string    `json:"thread_id"`
	MessageIDs []string  `json:"message_ids"`
	Partial    bool      `json:"partial"`
	SentAt     time.Time `json:"sent_at"`
	// Path is the sender's PATH, so `sigillum wake` finds the agent's binary
	// even when started from a gateway with a minimal environment.
	Path string `json:"path,omitempty"`
}

// NewID returns "<UTC yyyymmddThhmmssZ>-<6 hex chars>". src defaults to crypto/rand.
func NewID(now time.Time, src io.Reader) string {
	if src == nil {
		src = rand.Reader
	}
	b := make([]byte, 3)
	if _, err := io.ReadFull(src, b); err != nil {
		panic(fmt.Sprintf("proof id randomness: %v", err))
	}
	return now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(b)
}

// Save writes the record atomically.
func Save(p paths.Paths, r Record) error {
	if err := os.MkdirAll(p.Proofs(), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(p.Proofs(), r.ID+".json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Load reads one record.
func Load(p paths.Paths, id string) (Record, error) {
	var r Record
	data, err := os.ReadFile(filepath.Join(p.Proofs(), id+".json"))
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(data, &r)
}

// List returns every record, newest first. Unreadable files are skipped.
func List(p paths.Paths) ([]Record, error) {
	entries, err := os.ReadDir(p.Proofs())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	recs := make([]Record, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		r, err := Load(p, strings.TrimSuffix(name, ".json"))
		if err != nil {
			continue
		}
		recs = append(recs, r)
	}
	sort.SliceStable(recs, func(i, j int) bool { return recs[i].SentAt.After(recs[j].SentAt) })
	return recs, nil
}

// Latest returns the newest record for a repository root.
func Latest(p paths.Paths, root string) (Record, bool, error) {
	recs, err := List(p)
	if err != nil {
		return Record{}, false, err
	}
	for _, r := range recs {
		if r.RepoRoot == root {
			return r, true, nil
		}
	}
	return Record{}, false, nil
}
