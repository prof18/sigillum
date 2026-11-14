package capture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/prof18/sigillum/internal/execx"
)

// androidSegment is screenrecord's own maximum: longer recordings chain
// segments and join them on stop.
var androidSegment = 180 * time.Second

func androidRemote(i int) string { return fmt.Sprintf("/sdcard/sigillum-rec-%d.mp4", i) }

// androidSettle lets screenrecord finish writing the file after SIGINT.
var androidSettle = 2 * time.Second

// AndroidScreenshot writes a PNG of the whole device screen to out.
func AndroidScreenshot(ctx context.Context, r execx.Runner, serial, out string) error {
	stdout, stderr, err := r.Run(ctx, nil, "", "adb", "-s", serial, "exec-out", "screencap", "-p")
	if err != nil {
		return toolError("adb", err, stderr)
	}
	// Some devices print linker warnings before the image.
	i := bytes.Index(stdout, pngSignature)
	if i < 0 {
		return errors.New("adb screencap returned no PNG")
	}
	return os.WriteFile(out, stdout[i:], 0o600)
}

// AndroidRecording records the device screen with screenrecord until stop,
// starting a new segment each time screenrecord reaches its own time limit.
// On stop it ends the current segment with pkill -INT, pulls every segment,
// joins them into out and deletes them from the device.
func AndroidRecording(start StartFunc, r execx.Runner, serial, out string) Recording {
	adb := func(args ...string) []string { return append([]string{"-s", serial}, args...) }
	return func(ctx context.Context, stop <-chan struct{}) error {
		limit := strconv.Itoa(int(androidSegment / time.Second))
		segments := 0
		for {
			began := time.Now()
			p, err := start(ctx, "adb", adb("shell", "screenrecord", "--time-limit", limit, androidRemote(segments))...)
			if err != nil {
				return err
			}
			segments++
			// The exit status tells nothing here: the segment length does.
			done := make(chan struct{})
			go func() { _ = p.Wait(); close(done) }()
			select {
			case <-done:
				// screenrecord reached its limit: keep recording in a new
				// segment. One that ends early failed or lost the device.
				if time.Since(began) >= androidSegment-2*time.Second {
					continue
				}
			case <-stop:
				if _, stderr, err := r.Run(ctx, nil, "", "adb", adb("shell", "pkill", "-INT", "screenrecord")...); err != nil {
					return toolError("adb", err, stderr)
				}
				select {
				case <-done:
				case <-time.After(finishTimeout):
					_ = p.Signal(os.Kill)
					return fmt.Errorf("screenrecord did not finish within %s", finishTimeout)
				}
			}
			break
		}
		time.Sleep(androidSettle)
		return pullSegments(ctx, r, adb, segments, out)
	}
}

// pullSegments copies the device segments to out, joining them when there
// are several, and deletes them from the device.
func pullSegments(ctx context.Context, r execx.Runner, adb func(...string) []string, segments int, out string) error {
	locals := []string{out}
	if segments > 1 {
		locals = make([]string, segments)
		for i := range locals {
			locals[i] = fmt.Sprintf("%s.part%d.mp4", out, i)
			defer func() { _ = os.Remove(locals[i]) }()
		}
	}
	for i, local := range locals {
		if _, stderr, err := r.Run(ctx, nil, "", "adb", adb("pull", androidRemote(i), local)...); err != nil {
			return toolError("adb", err, stderr)
		}
		if _, stderr, err := r.Run(ctx, nil, "", "adb", adb("shell", "rm", androidRemote(i))...); err != nil {
			return toolError("adb", err, stderr)
		}
	}
	if segments > 1 {
		return concatVideos(ctx, r, locals, out)
	}
	return nil
}

// concatVideos joins same-format mp4 files into out without re-encoding.
func concatVideos(ctx context.Context, r execx.Runner, parts []string, out string) error {
	list := out + ".concat.txt"
	var b strings.Builder
	for _, part := range parts {
		fmt.Fprintf(&b, "file '%s'\n", strings.ReplaceAll(part, "'", `'\''`))
	}
	if err := os.WriteFile(list, []byte(b.String()), 0o600); err != nil {
		return err
	}
	defer func() { _ = os.Remove(list) }()
	if _, stderr, err := r.Run(ctx, nil, "", "ffmpeg", "-y", "-loglevel", "error", "-f", "concat", "-safe", "0",
		"-i", list, "-c", "copy", "-movflags", "+faststart", out); err != nil {
		return toolError("ffmpeg", err, stderr)
	}
	return nil
}
