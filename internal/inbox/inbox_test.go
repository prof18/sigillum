package inbox

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prof18/sigillum/internal/paths"
	"github.com/prof18/sigillum/internal/proof"
)

var now = time.Date(2026, 10, 26, 10, 15, 0, 0, time.UTC)

func testPaths(t *testing.T) paths.Paths {
	t.Helper()
	return paths.New(t.TempDir(), func(string) string { return "" })
}

var words = []string{"placet", "ok", "👍", "✅", "lgtm", "va bene", "perfetto"}

func TestClassify(t *testing.T) {
	for _, tt := range []struct {
		name string
		e    Entry
		want Kind
	}{
		{"word", Entry{Text: "ok"}, Approval},
		{"spaced mixed case", Entry{Text: "  Va Bene "}, Approval},
		{"emoji text", Entry{Text: "👍"}, Approval},
		{"reaction", Entry{Reaction: "✅"}, Approval},
		{"other reaction", Entry{Reaction: "👎"}, Feedback},
		{"photo with ok", Entry{Text: "ok", Media: []string{"/x.jpg"}}, Feedback},
		{"sentence", Entry{Text: "ok but the button is off"}, Feedback},
		{"empty", Entry{}, Feedback},
	} {
		if got := Classify(tt.e, words); got != tt.want {
			t.Errorf("%s: Classify = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestWriteAndUnreadIgnoreTmp(t *testing.T) {
	p := testPaths(t)
	if err := Write(p, Entry{ProofID: "p1", Text: "first", ReceivedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, Entry{ProofID: "p1", Text: "second", ReceivedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Inbox("p1"), "9.json.tmp"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Unread(p, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Text != "first" || got[1].Text != "second" {
		t.Fatalf("unread = %+v", got)
	}
	if err := MarkRead(got[:1], now); err != nil {
		t.Fatal(err)
	}
	got, _ = Unread(p, "p1")
	if len(got) != 1 || got[0].Text != "second" {
		t.Fatalf("after mark = %+v", got)
	}
	all, _ := All(p, "p1")
	if err := MarkUnread(all[:1]); err != nil {
		t.Fatal(err)
	}
	if got, _ = Unread(p, "p1"); len(got) != 2 {
		t.Fatalf("after unmark = %+v", got)
	}
	if empty, err := Unread(p, "none"); err != nil || len(empty) != 0 {
		t.Fatalf("missing inbox = %v %v", empty, err)
	}
}

func TestConcurrentMarkReadKeepsEntriesValid(t *testing.T) {
	p := testPaths(t)
	if err := Write(p, Entry{ProofID: "p1", Text: strings.Repeat("feedback ", 4000), ReceivedAt: now}); err != nil {
		t.Fatal(err)
	}
	es, _ := Unread(p, "p1")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { _ = MarkRead(es, now) })
	}
	wg.Wait()
	all, err := All(p, "p1")
	if err != nil || len(all) != 1 || all[0].ReadAt == nil {
		t.Fatalf("after concurrent reads: %d entries, %v", len(all), err)
	}
	left, _ := os.ReadDir(p.Inbox("p1"))
	if len(left) != 1 {
		t.Fatalf("leftover files: %v", left)
	}
}

func TestPrune(t *testing.T) {
	p := testPaths(t)
	dir := p.Inbox("p1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	photo := filepath.Join(dir, "1-0.jpg")
	if err := os.WriteFile(photo, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, Entry{ProofID: "p1", Text: "old read", Media: []string{photo}, ReceivedAt: now.Add(-800 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, Entry{ProofID: "p1", Text: "old unread", ReceivedAt: now.Add(-2000 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, Entry{ProofID: "p1", Text: "recent read", ReceivedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, Entry{ProofID: "p2", Text: "only old read", ReceivedAt: now.Add(-800 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	all, _ := Unread(p, "p1") // oldest first: old unread, old read, recent read
	if err := MarkRead([]Entry{all[1]}, now.Add(-721*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := MarkRead([]Entry{all[2]}, now.Add(-719*time.Hour)); err != nil {
		t.Fatal(err)
	}
	p2, _ := Unread(p, "p2")
	if err := MarkRead(p2, now.Add(-721*time.Hour)); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(p.Sessions(), 0o700); err != nil {
		t.Fatal(err)
	}
	oldSession := filepath.Join(p.Sessions(), "claude-old.json")
	newSession := filepath.Join(p.Sessions(), "claude-new.json")
	oldLock := filepath.Join(p.Sessions(), "claude-old.lock")
	for _, f := range []string{oldSession, newSession, oldLock} {
		if err := os.WriteFile(f, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(oldSession, now.Add(-31*24*time.Hour), now.Add(-31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(oldLock, now.Add(-31*24*time.Hour), now.Add(-31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(newSession, now.Add(-29*24*time.Hour), now.Add(-29*24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	if err := Prune(p, now); err != nil {
		t.Fatal(err)
	}
	left, err := All(p, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 2 || left[0].Text != "old unread" || left[1].Text != "recent read" {
		t.Fatalf("left = %+v", left)
	}
	if _, err := os.Stat(photo); !os.IsNotExist(err) {
		t.Fatalf("media of a pruned entry kept: %v", err)
	}
	// p2 is empty now, but was just touched: a writer may be about to fill it.
	if _, err := os.Stat(p.Inbox("p2")); err != nil {
		t.Fatalf("freshly emptied inbox dir removed: %v", err)
	}
	if err := os.Chtimes(p.Inbox("p2"), now.Add(-2*time.Hour), now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := Prune(p, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.Inbox("p2")); !os.IsNotExist(err) {
		t.Fatalf("old empty inbox dir kept: %v", err)
	}
	if _, err := os.Stat(oldSession); !os.IsNotExist(err) {
		t.Fatalf("old session kept: %v", err)
	}
	if _, err := os.Stat(newSession); err != nil {
		t.Fatalf("recent session pruned: %v", err)
	}
	// A lock file may be held by another process; unlinking it would let two
	// holders in at once.
	if _, err := os.Stat(oldLock); err != nil {
		t.Fatalf("session lock pruned: %v", err)
	}
}

func TestPruneKeepsDirAWriterJustCreated(t *testing.T) {
	p := testPaths(t)
	if err := os.MkdirAll(p.Inbox("p1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Prune(p, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, Entry{ProofID: "p1", Text: "late", ReceivedAt: now}); err != nil {
		t.Fatalf("writer lost its dir: %v", err)
	}
}

func TestPruneKeepsMediaOutsideInbox(t *testing.T) {
	p := testPaths(t)
	outside := filepath.Join(t.TempDir(), "keep.png")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, Entry{ProofID: "p1", Media: []string{outside}, ReceivedAt: now}); err != nil {
		t.Fatal(err)
	}
	es, _ := Unread(p, "p1")
	_ = MarkRead(es, now.Add(-800*time.Hour))
	if err := Prune(p, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("file outside the inbox deleted: %v", err)
	}
}

func saveProof(t *testing.T, p paths.Paths, r proof.Record) {
	t.Helper()
	if err := proof.Save(p, r); err != nil {
		t.Fatal(err)
	}
}

func TestMatch(t *testing.T) {
	p := testPaths(t)
	saveProof(t, p, proof.Record{ID: "a-old", Project: "myapp", ChatID: "111111111", ThreadID: "40", MessageIDs: []string{"10", "11"}, SentAt: now.Add(-time.Hour)})
	saveProof(t, p, proof.Record{ID: "a-new", Project: "myapp", ChatID: "111111111", ThreadID: "40", MessageIDs: []string{"20"}, SentAt: now})
	saveProof(t, p, proof.Record{ID: "b", Project: "other", ChatID: "111111111", MessageIDs: []string{"30"}, SentAt: now})
	saveProof(t, p, proof.Record{ID: "c", Project: "third", ChatID: "111111111", MessageIDs: []string{"50"}, SentAt: now})
	// A newer proof of the same project sent to another chat (backend changed).
	saveProof(t, p, proof.Record{ID: "a-elsewhere", Project: "myapp", ChatID: "999", ThreadID: "5", MessageIDs: []string{"20"}, SentAt: now.Add(time.Hour)})
	topics := map[string]string{"third": "60"}

	for _, tt := range []struct {
		name string
		m    Message
		want string
	}{
		{"reply to an older proof", Message{ChatID: "111111111", ReplyTo: "11", ThreadID: "40"}, "a-old"},
		{"plain message in the proof thread", Message{ChatID: "111111111", ThreadID: "40"}, "a-new"},
		{"reply in another chat", Message{ChatID: "999", ReplyTo: "11"}, ""},
		{"unknown thread", Message{ChatID: "111111111", ThreadID: "77"}, ""},
		{"thread from [topics]", Message{ChatID: "111111111", ThreadID: "60"}, "c"},
		{"no thread, no reply", Message{ChatID: "111111111"}, ""},
	} {
		got, ok, err := Match(p, topics, tt.m)
		if err != nil {
			t.Fatal(err)
		}
		if (tt.want == "") == ok || (ok && got.ID != tt.want) {
			t.Errorf("%s: got %q ok=%v, want %q", tt.name, got.ID, ok, tt.want)
		}
	}
}

func TestMatchLearnsThread(t *testing.T) {
	p := testPaths(t)
	saveProof(t, p, proof.Record{ID: "b", Project: "other", ChatID: "111111111", MessageIDs: []string{"30"}, SentAt: now})
	if _, ok, _ := Match(p, nil, Message{ChatID: "111111111", ThreadID: "70"}); ok {
		t.Fatal("thread matched before it was learned")
	}
	if got, ok, err := Match(p, nil, Message{ChatID: "111111111", ReplyTo: "30", ThreadID: "70"}); err != nil || !ok || got.ID != "b" {
		t.Fatalf("reply match = %q %v %v", got.ID, ok, err)
	}
	data, err := os.ReadFile(p.Threads())
	if err != nil || string(data) != "{\n  \"70\": \"other\"\n}\n" {
		t.Fatalf("threads.json = %q %v", data, err)
	}
	if got, ok, _ := Match(p, nil, Message{ChatID: "111111111", ThreadID: "70"}); !ok || got.ID != "b" {
		t.Fatalf("learned thread = %q %v", got.ID, ok)
	}
}

func TestPendingIgnoresStaleMarkers(t *testing.T) {
	p := paths.New(t.TempDir(), func(string) string { return "" })
	dir := p.Inbox("proof1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	fresh := filepath.Join(dir, "1.pending")
	stale := filepath.Join(dir, "2.pending")
	for _, f := range []string{fresh, stale} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := now.Add(-PendingMaxAge - time.Minute)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	if n := Pending(p, "proof1", now); n != 1 {
		t.Fatalf("Pending = %d", n)
	}
	if n := Pending(p, "missing", now); n != 0 {
		t.Fatalf("Pending(missing) = %d", n)
	}
}

func TestPruneRemovesStaleMarkers(t *testing.T) {
	p := paths.New(t.TempDir(), func(string) string { return "" })
	dir := p.Inbox("proof1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	stale, fresh := filepath.Join(dir, "1.pending"), filepath.Join(dir, "2.pending")
	for _, f := range []string{stale, fresh} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := now.Add(-PendingMaxAge - time.Minute)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	if err := Prune(p, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("stale marker kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("fresh marker removed")
	}
}

func TestPruneWaitLocksAndWakeLogs(t *testing.T) {
	p := paths.New(t.TempDir(), func(string) string { return "" })
	now := time.Date(2026, 10, 26, 10, 15, 0, 0, time.UTC)
	old := now.Add(-31 * 24 * time.Hour)
	files := map[string]bool{
		p.WaitLock("old"):                        false,
		p.WakeLock("old"):                        false,
		p.WaitLock("new"):                        true,
		filepath.Join(p.WakeLogs(), "old-1.log"): false,
		filepath.Join(p.WakeLogs(), "new-1.log"): true,
	}
	for f, kept := range files {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if !kept {
			if err := os.Chtimes(f, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := Prune(p, now); err != nil {
		t.Fatal(err)
	}
	for f, kept := range files {
		if _, err := os.Stat(f); (err == nil) != kept {
			t.Errorf("%s: kept=%v, stat err %v", f, kept, err)
		}
	}
}
