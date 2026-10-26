package logfile

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	w, err := Open(path, 100)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	a := bytes.Repeat([]byte("a"), 60)
	b := bytes.Repeat([]byte("b"), 60)
	c := bytes.Repeat([]byte("c"), 60)
	for _, chunk := range [][]byte{a, b} {
		if _, err := w.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	assertFile(t, path+".1", a)
	assertFile(t, path, b)
	if _, err := w.Write(c); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path+".1", b)
	assertFile(t, path, c)
}

func TestOpenAppendsToExisting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := Open(path, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("new")); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	assertFile(t, path, []byte("oldnew"))
}

func TestStrip(t *testing.T) {
	in := "\x1b[8A\x1b[J· Connected\x1b]8;;https://x\x07name\x1b]8;;\x07"
	if got := Strip(in); got != "· Connectedname" {
		t.Fatalf("Strip = %q", got)
	}
}

func assertFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s = %q, want %q", filepath.Base(path), got, want)
	}
}

func TestEventAppendsOneLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "sigillum.log")
	now := time.Date(2026, 10, 26, 10, 15, 0, 0, time.UTC)
	Event(path, now, "send", "proof", "p1", "files", "2")
	Event(path, now, "skip", "reason", "docs only")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "2026-10-26T10:15:00Z send proof=p1 files=2\n2026-10-26T10:15:00Z skip reason=\"docs only\"\n"
	if string(got) != want {
		t.Fatalf("log = %q, want %q", got, want)
	}
}

func TestEventIgnoresErrors(_ *testing.T) {
	Event(filepath.Join("/dev/null", "x", "y.log"), time.Now(), "noop")
}
