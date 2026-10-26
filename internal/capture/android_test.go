package capture

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAndroidScreenshotTrimsWarningPrefix(t *testing.T) {
	out := filepath.Join(t.TempDir(), "shot.png")
	img := append(append([]byte{}, pngSig...), 1, 2, 3)
	r := &fakeRunner{fn: func(string, []string) ([]byte, []byte, error) {
		return append([]byte("WARNING: linker: something\n"), img...), nil, nil
	}}
	if err := AndroidScreenshot(t.Context(), r, "SERIAL", out); err != nil {
		t.Fatal(err)
	}
	if got := r.commands(); len(got) != 1 || got[0] != "adb -s SERIAL exec-out screencap -p" {
		t.Fatalf("commands = %q", got)
	}
	if b, _ := os.ReadFile(out); !bytes.Equal(b, img) {
		t.Fatalf("file = %q", b)
	}
}

func TestAndroidScreenshotWithoutSignatureFails(t *testing.T) {
	out := filepath.Join(t.TempDir(), "shot.png")
	r := &fakeRunner{fn: func(string, []string) ([]byte, []byte, error) {
		return []byte("error: device offline"), nil, nil
	}}
	if err := AndroidScreenshot(t.Context(), r, "SERIAL", out); err == nil {
		t.Fatal("no error")
	}
}

func TestAndroidRecordingSequence(t *testing.T) {
	androidSettle = 0
	r := &fakeRunner{}
	p := &fakeProc{done: make(chan struct{})}
	var started string
	start := func(_ context.Context, name string, args ...string) (Process, error) {
		started = name + " " + strings.Join(args, " ")
		return p, nil
	}
	// pkill makes the device-side screenrecord, and so the adb shell, exit.
	r.fn = func(_ string, args []string) ([]byte, []byte, error) {
		if strings.Contains(strings.Join(args, " "), "pkill") {
			_ = p.Signal(os.Interrupt)
		}
		return nil, nil, nil
	}
	stop := make(chan struct{})
	close(stop)
	if err := AndroidRecording(start, r, "SERIAL", "/tmp/o.mp4")(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	got := append([]string{started}, r.commands()...)
	want := []string{
		"adb -s SERIAL shell screenrecord --time-limit 30 /sdcard/sigillum-rec.mp4",
		"adb -s SERIAL shell pkill -INT screenrecord",
		"adb -s SERIAL pull /sdcard/sigillum-rec.mp4 /tmp/o.mp4",
		"adb -s SERIAL shell rm /sdcard/sigillum-rec.mp4",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
