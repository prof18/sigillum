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
		"adb -s SERIAL shell screenrecord --time-limit 180 /sdcard/sigillum-rec-0.mp4",
		"adb -s SERIAL shell pkill -INT screenrecord",
		"adb -s SERIAL pull /sdcard/sigillum-rec-0.mp4 /tmp/o.mp4",
		"adb -s SERIAL shell rm /sdcard/sigillum-rec-0.mp4",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAndroidRecordingChainsSegmentsPastTheScreenrecordLimit(t *testing.T) {
	androidSettle = 0
	prev := androidSegment
	androidSegment = 0 // every segment counts as having reached the limit
	t.Cleanup(func() { androidSegment = prev })
	out := filepath.Join(t.TempDir(), "o.mp4")
	stop := make(chan struct{})
	first := &fakeProc{done: make(chan struct{})}
	close(first.done) // screenrecord reached its limit
	second := &fakeProc{done: make(chan struct{})}
	var started []string
	start := func(_ context.Context, name string, args ...string) (Process, error) {
		started = append(started, name+" "+strings.Join(args, " "))
		if len(started) == 1 {
			return first, nil
		}
		close(stop)
		return second, nil
	}
	r := &fakeRunner{}
	r.fn = func(_ string, args []string) ([]byte, []byte, error) {
		if strings.Contains(strings.Join(args, " "), "pkill") {
			_ = second.Signal(os.Interrupt)
		}
		return nil, nil, nil
	}
	if err := AndroidRecording(start, r, "SERIAL", out)(t.Context(), stop); err != nil {
		t.Fatal(err)
	}
	got := append(append([]string{}, started...), r.commands()...)
	want := []string{
		"adb -s SERIAL shell screenrecord --time-limit 0 /sdcard/sigillum-rec-0.mp4",
		"adb -s SERIAL shell screenrecord --time-limit 0 /sdcard/sigillum-rec-1.mp4",
		"adb -s SERIAL shell pkill -INT screenrecord",
		"adb -s SERIAL pull /sdcard/sigillum-rec-0.mp4 " + out + ".part0.mp4",
		"adb -s SERIAL shell rm /sdcard/sigillum-rec-0.mp4",
		"adb -s SERIAL pull /sdcard/sigillum-rec-1.mp4 " + out + ".part1.mp4",
		"adb -s SERIAL shell rm /sdcard/sigillum-rec-1.mp4",
		"ffmpeg -y -loglevel error -f concat -safe 0 -i " + out + ".concat.txt -c copy -movflags +faststart " + out,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("commands:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAndroidRecordingSegmentEndingEarlyFinishesTheRecording(t *testing.T) {
	androidSettle = 0
	p := &fakeProc{done: make(chan struct{})}
	close(p.done) // e.g. the device went away
	starts := 0
	start := func(context.Context, string, ...string) (Process, error) {
		starts++
		return p, nil
	}
	r := &fakeRunner{}
	if err := AndroidRecording(start, r, "SERIAL", "/tmp/o.mp4")(t.Context(), make(chan struct{})); err != nil {
		t.Fatal(err)
	}
	if starts != 1 {
		t.Fatalf("started %d segments, want 1", starts)
	}
	want := []string{
		"adb -s SERIAL pull /sdcard/sigillum-rec-0.mp4 /tmp/o.mp4",
		"adb -s SERIAL shell rm /sdcard/sigillum-rec-0.mp4",
	}
	if got := r.commands(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("commands = %q", got)
	}
}
