// Package inbox stores the replies to a proof (INBOX_DIR/<proof-id>/) and
// classifies them. Writers (the Hermes plugin, the telegram listener) store raw
// content only; readers decide approval vs feedback with Classify.
package inbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/paths"
)

// Retention bounds for Prune.
const (
	ReadRetention    = 720 * time.Hour
	SessionRetention = 30 * 24 * time.Hour
	emptyDirGrace    = time.Hour
)

// ApprovalReactions approve a proof whatever the approval words are.
var ApprovalReactions = []string{"👍", "✅"}

// Entry is one INBOX_DIR/<proof-id>/<received-at-nanos>.json file.
type Entry struct {
	ProofID    string     `json:"proof_id"`
	Text       string     `json:"text"`
	Reaction   string     `json:"reaction"`
	Media      []string   `json:"media"`
	FromUserID string     `json:"from_user_id"`
	MessageID  string     `json:"message_id"`
	ReceivedAt time.Time  `json:"received_at"`
	ReadAt     *time.Time `json:"read_at"`

	path string
}

// Kind is a reader's view of an entry.
type Kind int

// Entry kinds.
const (
	Feedback Kind = iota
	Approval
)

// Classify returns Approval for an approval reaction, or for a text-only entry
// whose trimmed, lowercased text is one of words; anything else is Feedback.
func Classify(e Entry, words []string) Kind {
	if e.Reaction != "" {
		if slices.Contains(ApprovalReactions, e.Reaction) {
			return Approval
		}
		return Feedback
	}
	if len(e.Media) > 0 {
		return Feedback
	}
	text := strings.ToLower(strings.TrimSpace(e.Text))
	if text == "" {
		return Feedback
	}
	for _, w := range words {
		if text == strings.ToLower(strings.TrimSpace(w)) {
			return Approval
		}
	}
	return Feedback
}

// Write stores e atomically under the proof's inbox, named after ReceivedAt in
// nanoseconds (bumped past any existing name).
func Write(p paths.Paths, e Entry) error {
	if e.ProofID == "" || strings.ContainsAny(e.ProofID, `/\`) || e.ProofID == "." || e.ProofID == ".." {
		return fmt.Errorf("inbox: bad proof id %q", e.ProofID)
	}
	dir := p.Inbox(e.ProofID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "entry-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Link fails when the name exists, so two replies in the same nanosecond
	// never overwrite each other.
	for n := e.ReceivedAt.UnixNano(); ; n++ {
		err := os.Link(tmp.Name(), filepath.Join(dir, strconv.FormatInt(n, 10)+".json"))
		if !errors.Is(err, os.ErrExist) {
			return err
		}
	}
}

// All returns every entry of a proof, oldest first. A missing inbox is empty;
// unreadable files are skipped.
func All(p paths.Paths, proofID string) ([]Entry, error) {
	dir := p.Inbox(proofID)
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, f.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var e Entry
		if json.Unmarshal(data, &e) != nil {
			continue
		}
		e.path = path
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return nameKey(out[i].path) < nameKey(out[j].path) })
	return out, nil
}

func nameKey(path string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSuffix(filepath.Base(path), ".json"), 10, 64)
	return n
}

// Unread returns the entries of a proof that were never marked read, oldest first.
func Unread(p paths.Paths, proofID string) ([]Entry, error) {
	all, err := All(p, proofID)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, e := range all {
		if e.ReadAt == nil {
			out = append(out, e)
		}
	}
	return out, nil
}

// MarkRead rewrites each entry atomically with read_at set to now.
func MarkRead(entries []Entry, now time.Time) error {
	t := now.UTC()
	return setReadAt(entries, &t)
}

// MarkUnread clears read_at again, for replies that could not be delivered.
func MarkUnread(entries []Entry) error { return setReadAt(entries, nil) }

func setReadAt(entries []Entry, at *time.Time) error {
	for _, e := range entries {
		if e.path == "" {
			return errors.New("inbox: entry was not read from disk")
		}
		e.ReadAt = at
		data, err := json.MarshalIndent(e, "", "  ")
		if err != nil {
			return err
		}
		if err := replace(e.path, append(data, '\n')); err != nil {
			return err
		}
	}
	return nil
}

// replace writes path atomically through a temp file of its own, so two
// readers marking the same entry never share a half-written temp file.
func replace(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "entry-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Prune deletes entries read more than ReadRetention ago with the media stored
// next to them, then inbox directories empty for an hour, then wait and wake
// locks and session state (.json) files not modified for SessionRetention, and
// wake logs older than ReadRetention. Unread entries are never deleted. It
// keeps going after an error and returns the first one.
func Prune(p paths.Paths, now time.Time) error {
	var first error
	keep := func(err error) {
		if err != nil && !errors.Is(err, os.ErrNotExist) && first == nil {
			first = err
		}
	}
	dirs, err := os.ReadDir(p.InboxRoot())
	keep(err)
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		entries, err := All(p, d.Name())
		keep(err)
		for _, e := range entries {
			if e.ReadAt == nil || now.Sub(*e.ReadAt) <= ReadRetention {
				continue
			}
			dir := filepath.Dir(e.path)
			for _, m := range e.Media {
				// Only files the writers copied into this inbox; never a path elsewhere.
				if filepath.Dir(filepath.Clean(m)) == dir {
					keep(os.Remove(m))
				}
			}
			keep(os.Remove(e.path))
		}
		// A marker older than PendingMaxAge belongs to a writer that died
		// mid-transcription; it would otherwise keep the dir forever.
		if files, err := os.ReadDir(p.Inbox(d.Name())); err == nil {
			for _, f := range files {
				if !strings.HasSuffix(f.Name(), ".pending") {
					continue
				}
				if info, err := f.Info(); err == nil && now.Sub(info.ModTime()) > PendingMaxAge {
					keep(os.Remove(filepath.Join(p.Inbox(d.Name()), f.Name())))
				}
			}
		}
		// A writer creates the dir before its entry; leave recently touched
		// dirs alone so it never loses the dir in between.
		dir := p.Inbox(d.Name())
		info, err := os.Stat(dir)
		if err != nil || now.Sub(info.ModTime()) < emptyDirGrace {
			continue
		}
		if left, err := os.ReadDir(dir); err == nil && len(left) == 0 {
			keep(os.Remove(dir))
		}
	}
	// Wait and wake locks of old proofs; Try skips one still held.
	if locks, err := filepath.Glob(filepath.Join(filepath.Dir(p.WaitLock("x")), "*.lock")); err == nil {
		for _, l := range locks {
			if info, err := os.Stat(l); err == nil && now.Sub(info.ModTime()) > SessionRetention {
				_, err := lockfile.Try(l, func() error { return os.Remove(l) })
				keep(err)
			}
		}
	}
	// Cancel markers a wait never picked up.
	if marks, err := filepath.Glob(filepath.Join(filepath.Dir(p.WaitLock("x")), "*.cancel")); err == nil {
		for _, m := range marks {
			if info, err := os.Stat(m); err == nil && now.Sub(info.ModTime()) > SessionRetention {
				keep(os.Remove(m))
			}
		}
	}
	if logs, err := os.ReadDir(p.WakeLogs()); err == nil {
		for _, l := range logs {
			if info, err := l.Info(); err == nil && now.Sub(info.ModTime()) > ReadRetention {
				keep(os.Remove(filepath.Join(p.WakeLogs(), l.Name())))
			}
		}
	}
	sessions, err := os.ReadDir(p.Sessions())
	keep(err)
	for _, s := range sessions {
		// Only state files: a .lock may be held, and unlinking it would let a
		// second holder in.
		if !strings.HasSuffix(s.Name(), ".json") {
			continue
		}
		info, err := s.Info()
		if err != nil || s.IsDir() || now.Sub(info.ModTime()) <= SessionRetention {
			continue
		}
		keep(os.Remove(filepath.Join(p.Sessions(), s.Name())))
	}
	return first
}

// PendingMaxAge is how long a ".pending" marker counts: a writer that died
// mid-transcription must not hold wait open forever.
const PendingMaxAge = 10 * time.Minute

// Pending counts the replies of a proof that a writer announced with a
// "<n>.pending" marker (a voice note being transcribed) but has not written yet.
func Pending(p paths.Paths, proofID string, now time.Time) int {
	files, err := os.ReadDir(p.Inbox(proofID))
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".pending") {
			continue
		}
		info, err := f.Info()
		if err != nil || now.Sub(info.ModTime()) > PendingMaxAge {
			continue
		}
		n++
	}
	return n
}
