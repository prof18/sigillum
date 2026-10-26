package capture

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

var pngSig = []byte("\x89PNG\r\n\x1a\n")

func TestIOSScreenshotArgv(t *testing.T) {
	out := filepath.Join(t.TempDir(), "shot.png")
	r := &fakeRunner{fn: func(_ string, args []string) ([]byte, []byte, error) {
		return nil, nil, os.WriteFile(args[len(args)-1], append(pngSig, 0), 0o600)
	}}
	if err := IOSScreenshot(t.Context(), r, "UDID-1", out); err != nil {
		t.Fatal(err)
	}
	want := "xcrun simctl io UDID-1 screenshot --type=png " + out
	if got := r.commands(); len(got) != 1 || got[0] != want {
		t.Fatalf("commands = %q, want %q", got, want)
	}
}

func TestIOSScreenshotRejectsNonPNG(t *testing.T) {
	out := filepath.Join(t.TempDir(), "shot.png")
	r := &fakeRunner{fn: func(_ string, args []string) ([]byte, []byte, error) {
		return nil, nil, os.WriteFile(args[len(args)-1], []byte("nope"), 0o600)
	}}
	if err := IOSScreenshot(t.Context(), r, "UDID-1", out); err == nil {
		t.Fatal("no error for a non-PNG output")
	}
}

func TestNewOutName(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 10, 26, 10, 15, 0, 0, time.UTC)
	p, err := NewOut(dir, IOS, "png", now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(p) != dir || !regexp.MustCompile(`^ios-20261026T101500Z-[0-9a-f]{6}\.png$`).MatchString(filepath.Base(p)) {
		t.Fatalf("path = %s", p)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("not reserved: %v", err)
	}
}

func TestNewOutSameTimeDiffers(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 10, 26, 10, 15, 0, 0, time.UTC)
	// The second call first draws the same suffix, collides and retries.
	src := bytes.NewReader([]byte{1, 2, 3, 1, 2, 3, 4, 5, 6})
	a, err := NewOut(dir, IOS, "png", now, src)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewOut(dir, IOS, "png", now, src)
	if err != nil {
		t.Fatal(err)
	}
	if a == b || filepath.Base(b) != "ios-20261026T101500Z-040506.png" {
		t.Fatalf("a = %s b = %s", a, b)
	}
}
