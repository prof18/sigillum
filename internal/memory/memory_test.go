package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prof18/sigillum/internal/paths"
)

func testPaths(t *testing.T) paths.Paths {
	t.Helper()
	return paths.New(t.TempDir(), func(string) string { return "" })
}

var t0 = time.Date(2026, 10, 26, 10, 0, 0, 0, time.UTC)

func TestRememberKeepsOnePerPlatform(t *testing.T) {
	p := testPaths(t)
	must(t, Remember(p, "/repo", Entry{Platform: "ios", Command: "sigillum capture ios --device A"}, t0))
	must(t, Remember(p, "/repo", Entry{Platform: "ios", Command: "sigillum capture ios --device B"}, t0.Add(time.Minute)))
	must(t, Remember(p, "/other", Entry{Platform: "ios", Command: "sigillum capture ios --device C"}, t0))
	entries, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries["/repo"]) != 1 {
		t.Fatalf("entries = %+v", entries)
	}
	if got := entries["/repo"]["ios"]; got.Command != "sigillum capture ios --device B" || !got.UpdatedAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("ios = %+v", got)
	}
	if entries["/other"]["ios"].Command != "sigillum capture ios --device C" {
		t.Fatal("other repo lost")
	}
}

func TestLineShowsLaunchAndAppIDNewestFirst(t *testing.T) {
	p := testPaths(t)
	must(t, Remember(p, "/repo", Entry{Platform: "web", Command: "sigillum capture web --url http://localhost:3000"}, t0))
	must(t, Remember(p, "/repo", Entry{Platform: "ios", Command: "sigillum capture ios --device A", Launch: "make run-ios", AppID: "com.example.app"}, t0.Add(time.Hour)))
	got := Line(p, "/repo")
	want := "ios: sigillum capture ios --device A (launch: make run-ios; app id: com.example.app) · web: sigillum capture web --url http://localhost:3000"
	if got != want {
		t.Fatalf("line = %q\nwant  %q", got, want)
	}
	if Line(p, "/nothing") != "" {
		t.Fatal("line for an unknown repo")
	}
}

func TestCorruptFileIsReplaced(t *testing.T) {
	p := testPaths(t)
	must(t, os.MkdirAll(filepath.Dir(p.Memory()), 0o700))
	must(t, os.WriteFile(p.Memory(), []byte("{not json"), 0o600))
	if Line(p, "/repo") != "" {
		t.Fatal("line from a corrupt file")
	}
	must(t, Remember(p, "/repo", Entry{Platform: "android", Command: "sigillum capture android --device S"}, t0))
	if !strings.HasPrefix(Line(p, "/repo"), "android: ") {
		t.Fatalf("line = %q", Line(p, "/repo"))
	}
	log, _ := os.ReadFile(p.Log())
	if !strings.Contains(string(log), "memory-corrupt") {
		t.Fatalf("log = %q", log)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
