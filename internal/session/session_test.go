package session

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/prof18/sigillum/internal/paths"
)

func testPaths(t *testing.T) paths.Paths {
	t.Helper()
	return paths.New(t.TempDir(), func(string) string { return "" })
}

func TestSessionRoundTrip(t *testing.T) {
	p := testPaths(t)
	if _, ok, err := LoadSession(p, "claude", "sess-1"); err != nil || ok {
		t.Fatalf("missing session: ok=%v err=%v", ok, err)
	}
	s := Session{Agent: "claude", SessionID: "sess-1", Root: "/repo", Baseline: "fp0", Blocked: []string{"fp3"}}
	if err := SaveSession(p, s); err != nil {
		t.Fatal(err)
	}
	got, ok, err := LoadSession(p, "claude", "sess-1")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if got.Baseline != "fp0" || got.Root != "/repo" || len(got.Blocked) != 1 || got.Blocked[0] != "fp3" {
		t.Fatalf("got %+v", got)
	}
	if _, err := os.Stat(filepath.Join(p.Sessions(), "claude-sess-1.json")); err != nil {
		t.Fatal(err)
	}
}

func TestSessionIDCannotEscape(t *testing.T) {
	p := testPaths(t)
	if err := SaveSession(p, Session{Agent: "pi", SessionID: "../../x/y"}); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(p.Sessions())
	if len(entries) != 1 || strings.Contains(entries[0].Name(), "/") {
		t.Fatalf("entries = %v", entries)
	}
	if _, ok, _ := LoadSession(p, "pi", "../../x/y"); !ok {
		t.Fatal("session not found by its own id")
	}
}

func TestBlockKeepsLast50(t *testing.T) {
	var s Session
	for i := range 60 {
		s.Block(fmt.Sprintf("fp%d", i))
	}
	if len(s.Blocked) != MaxBlocked || s.Blocked[0] != "fp10" || s.Blocked[MaxBlocked-1] != "fp59" {
		t.Fatalf("blocked = %v", s.Blocked)
	}
	if !s.IsBlocked("fp59") || s.IsBlocked("fp0") {
		t.Fatal("IsBlocked")
	}
}

func TestRepoKeyIsSHA256OfCleanRoot(t *testing.T) {
	sum := sha256.Sum256([]byte("/a/repo"))
	if got := RepoKey("/a/repo/"); got != hex.EncodeToString(sum[:]) {
		t.Fatalf("key = %s", got)
	}
}

func TestClearRepoKeepsLast20(t *testing.T) {
	p := testPaths(t)
	for i := range 25 {
		if err := ClearRepo(p, "/repo", fmt.Sprintf("fp%d", i), fmt.Sprintf("proof%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	r, err := LoadRepo(p, "/repo")
	if err != nil {
		t.Fatal(err)
	}
	if r.Root != "/repo" || len(r.Cleared) != MaxCleared || r.Cleared[0] != "fp5" || r.LastProofID != "proof24" {
		t.Fatalf("repo = %+v", r)
	}
	if !r.IsCleared("fp24") || r.IsCleared("fp4") {
		t.Fatal("IsCleared")
	}
	// A skip carries no proof id and keeps the last one.
	if err := ClearRepo(p, "/repo", "fp25", ""); err != nil {
		t.Fatal(err)
	}
	if r, _ := LoadRepo(p, "/repo"); r.LastProofID != "proof24" {
		t.Fatalf("last proof = %q", r.LastProofID)
	}
	if _, err := os.Stat(filepath.Join(p.Repos(), RepoKey("/repo")+".json")); err != nil {
		t.Fatal(err)
	}
}

func TestLoadRepoMissing(t *testing.T) {
	r, err := LoadRepo(testPaths(t), "/none")
	if err != nil || len(r.Cleared) != 0 || r.Root != "/none" {
		t.Fatalf("r=%+v err=%v", r, err)
	}
}

func TestConcurrentClearRepoLosesNothing(t *testing.T) {
	p := testPaths(t)
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			if err := ClearRepo(p, "/repo", fmt.Sprintf("fp%d", i), ""); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	r, _ := LoadRepo(p, "/repo")
	for i := range 10 {
		if !r.IsCleared(fmt.Sprintf("fp%d", i)) {
			t.Fatalf("fp%d lost: %v", i, r.Cleared)
		}
	}
}

func TestSetNoUI(t *testing.T) {
	p := paths.New(t.TempDir(), func(string) string { return "" })
	if err := ClearRepo(p, "/repo", "fp1", ""); err != nil {
		t.Fatal(err)
	}
	if err := SetNoUI(p, "/repo", true, "a library"); err != nil {
		t.Fatal(err)
	}
	r, err := LoadRepo(p, "/repo")
	if err != nil || !r.NoUI || r.NoUIReason != "a library" || !r.IsCleared("fp1") {
		t.Fatalf("repo = %+v, err = %v", r, err)
	}
	if err := SetNoUI(p, "/repo", false, ""); err != nil {
		t.Fatal(err)
	}
	if r, _ := LoadRepo(p, "/repo"); r.NoUI || r.NoUIReason != "" {
		t.Fatalf("repo = %+v", r)
	}
}
