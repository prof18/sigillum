package capture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/prof18/sigillum/internal/execx"
)

const androidRemote = "/sdcard/sigillum-rec.mp4"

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

// AndroidRecording records the device screen with screenrecord, stops it with
// pkill -INT, then pulls the file to out and deletes it from the device.
func AndroidRecording(start StartFunc, r execx.Runner, serial, out string) Recording {
	adb := func(args ...string) []string { return append([]string{"-s", serial}, args...) }
	return func(ctx context.Context, stop <-chan struct{}) error {
		p, err := start(ctx, "adb", adb("shell", "screenrecord", "--time-limit", strconv.Itoa(MaxVideoSeconds), androidRemote)...)
		if err != nil {
			return err
		}
		done := make(chan error, 1)
		go func() { done <- p.Wait() }()
		select {
		case <-done: // screenrecord hit its own time limit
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
		time.Sleep(androidSettle)
		if _, stderr, err := r.Run(ctx, nil, "", "adb", adb("pull", androidRemote, out)...); err != nil {
			return toolError("adb", err, stderr)
		}
		if _, stderr, err := r.Run(ctx, nil, "", "adb", adb("shell", "rm", androidRemote)...); err != nil {
			return toolError("adb", err, stderr)
		}
		return nil
	}
}
