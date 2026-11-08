package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMadeReadsOldLinesWithoutPlatform(t *testing.T) {
	d, _, _ := testDeps(t)
	old := filepath.Join(t.TempDir(), "old.png")
	if err := os.MkdirAll(d.Paths.State, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(madePath(d.Paths), []byte(old+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := markMade(d.Paths, "ios", filepath.Join(t.TempDir(), "new.png")); err != nil {
		t.Fatal(err)
	}
	if platform, ok := lookupMade(d.Paths, old); !ok || platform != "" {
		t.Fatalf("old line = %q %v", platform, ok)
	}
	list := readMade(madePath(d.Paths))
	if len(list) != 2 || list[1].platform != "ios" {
		t.Fatalf("list = %+v", list)
	}
}
