// Package memory remembers, per repository, the last capture that worked on
// each platform, so agents can repeat it.
package memory

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/paths"
)

// Entry is one remembered capture.
type Entry struct {
	Platform  string    `json:"platform"`
	Command   string    `json:"command"`
	Device    string    `json:"device,omitempty"`
	URL       string    `json:"url,omitempty"`
	Launch    string    `json:"launch,omitempty"`
	AppID     string    `json:"app_id,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Entries maps repo root → platform → entry.
type Entries map[string]map[string]Entry

// Load reads MEMORY_FILE. A missing file is empty; a corrupt one is an error.
func Load(p paths.Paths) (Entries, error) {
	data, err := os.ReadFile(p.Memory())
	if errors.Is(err, os.ErrNotExist) {
		return Entries{}, nil
	}
	if err != nil {
		return nil, err
	}
	var e Entries
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, err
	}
	if e == nil {
		e = Entries{}
	}
	return e, nil
}

// Remember upserts e for root, keeping one entry per platform. A corrupt file
// is replaced and logged.
func Remember(p paths.Paths, root string, e Entry, now time.Time) error {
	return lockfile.With(p.Memory()+".lock", func() error {
		all, err := Load(p)
		if err != nil {
			logfile.Event(p.Log(), now, "memory-corrupt", "error", err.Error())
			all = Entries{}
		}
		if all[root] == nil {
			all[root] = map[string]Entry{}
		}
		e.UpdatedAt = now.UTC()
		all[root][e.Platform] = e
		data, err := json.MarshalIndent(all, "", "  ")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(p.Memory()), 0o700); err != nil {
			return err
		}
		tmp := p.Memory() + ".tmp"
		if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, p.Memory())
	})
}

// Line describes root's remembered captures on one line, newest platform
// first, or returns "" when there are none.
func Line(p paths.Paths, root string) string {
	all, err := Load(p)
	if err != nil || len(all[root]) == 0 {
		return ""
	}
	entries := make([]Entry, 0, len(all[root]))
	for _, e := range all[root] {
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		if !entries[i].UpdatedAt.Equal(entries[j].UpdatedAt) {
			return entries[i].UpdatedAt.After(entries[j].UpdatedAt)
		}
		return entries[i].Platform < entries[j].Platform
	})
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		s := e.Platform + ": " + e.Command
		var extra []string
		if e.Launch != "" {
			extra = append(extra, "launch: "+e.Launch)
		}
		if e.AppID != "" {
			extra = append(extra, "app id: "+e.AppID)
		}
		if len(extra) > 0 {
			s += " (" + strings.Join(extra, "; ") + ")"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " · ")
}
