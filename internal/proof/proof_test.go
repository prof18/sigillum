package proof

import (
	"bytes"
	"regexp"
	"testing"
	"time"

	"github.com/prof18/sigillum/internal/paths"
)

func TestNewID(t *testing.T) {
	id := NewID(time.Date(2026, 10, 26, 10, 15, 0, 0, time.UTC), bytes.NewReader([]byte{0xa1, 0xb2, 0xc3}))
	if id != "20261026T101500Z-a1b2c3" {
		t.Fatalf("id = %q", id)
	}
	if !regexp.MustCompile(`^\d{8}T\d{6}Z-[0-9a-f]{6}$`).MatchString(NewID(time.Now(), nil)) {
		t.Fatal("random id has the wrong shape")
	}
}

func TestSaveLoadLatest(t *testing.T) {
	p := paths.New(t.TempDir(), func(string) string { return "" })
	t0 := time.Date(2026, 10, 26, 10, 0, 0, 0, time.UTC)
	recs := []Record{
		{ID: "a", RepoRoot: "/r1", SentAt: t0},
		{ID: "b", RepoRoot: "/r1", SentAt: t0.Add(time.Minute), MessageIDs: []string{"9"}, Partial: true},
		{ID: "c", RepoRoot: "/r2", SentAt: t0.Add(2 * time.Minute)},
	}
	for _, r := range recs {
		if err := Save(p, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Load(p, "b")
	if err != nil || got.MessageIDs[0] != "9" || !got.Partial {
		t.Fatalf("Load = %+v, %v", got, err)
	}
	latest, ok, err := Latest(p, "/r1")
	if err != nil || !ok || latest.ID != "b" {
		t.Fatalf("Latest = %+v, %v, %v", latest, ok, err)
	}
	if _, ok, _ := Latest(p, "/none"); ok {
		t.Fatal("Latest found a proof for an unknown root")
	}
	all, err := List(p)
	if err != nil || len(all) != 3 {
		t.Fatalf("List = %d, %v", len(all), err)
	}
}
