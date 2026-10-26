package capture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"github.com/prof18/sigillum/internal/execx"
)

// Viewport is the emulated browser window.
type Viewport struct {
	Width, Height int64
	Scale         float64
	Mobile        bool
}

// mobileUA is an iPhone Safari user agent, sent with --mobile.
const mobileUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"

// fullPageRatio caps full-page captures at this many viewport widths, so the
// image stays inside Telegram's photo limits.
const fullPageRatio = 6

// ResolveViewport returns width×height at scale 1, or the 390×844 @3x phone preset when mobile.
func ResolveViewport(width, height int64, mobile bool) Viewport {
	if mobile {
		return Viewport{Width: 390, Height: 844, Scale: 3, Mobile: true}
	}
	return Viewport{Width: width, Height: height, Scale: 1}
}

// ClampSeconds returns n limited to 1..MaxVideoSeconds; zero or less means the maximum.
func ClampSeconds(n int) int {
	if n <= 0 || n > MaxVideoSeconds {
		return MaxVideoSeconds
	}
	return n
}

// openPage emulates vp, loads url and lets it settle.
func openPage(url string, vp Viewport) []chromedp.Action[chromedp.Void] {
	opts := []chromedp.EmulateViewportOption{chromedp.EmulateScale(vp.Scale)}
	if vp.Mobile {
		opts = append(opts, chromedp.EmulateMobile, chromedp.EmulateTouch, chromedp.EmulatePortrait)
	}
	steps := []chromedp.Action[chromedp.Void]{chromedp.EmulateViewport(vp.Width, vp.Height, opts...)}
	if vp.Mobile {
		steps = append(steps, chromedp.Func(func(ctx context.Context, _ *chromedp.Target) error {
			_, err := chromedp.Call(ctx, emulation.SetUserAgentOverride, emulation.SetUserAgentOverrideParams{UserAgent: mobileUA})
			return err
		}))
	}
	return append(steps, chromedp.Navigate(url), chromedp.WaitReady(chromedp.CSS("body")), chromedp.Sleep(500*time.Millisecond))
}

// WebScreenshot writes a PNG of url to out: the viewport, or with fullPage the
// whole page up to fullPageRatio viewport widths tall.
func WebScreenshot(ctx context.Context, url string, vp Viewport, fullPage bool, out string) error {
	bctx, cancel := chromedp.NewContext(ctx)
	defer cancel()
	if err := chromedp.Do(bctx, openPage(url, vp)...); err != nil {
		return fmt.Errorf("load %s: %w", url, err)
	}
	var (
		img []byte
		err error
	)
	switch {
	case !fullPage:
		img, err = chromedp.Run(bctx, chromedp.CaptureScreenshot())
	default:
		var height float64
		height, err = chromedp.Run(bctx, chromedp.Evaluate[float64](`Math.max(document.documentElement.scrollHeight, document.body ? document.body.scrollHeight : 0)`))
		if err != nil {
			break
		}
		limit := float64(fullPageRatio * vp.Width)
		if height <= limit {
			img, err = chromedp.Run(bctx, chromedp.FullScreenshot(100))
			break
		}
		var res page.CaptureScreenshotResult
		res, err = chromedp.Call(bctx, page.CaptureScreenshot, page.CaptureScreenshotParams{
			Format:                page.CaptureScreenshotFormatPng,
			Clip:                  &page.Viewport{Width: float64(vp.Width), Height: limit, Scale: 1},
			CaptureBeyondViewport: new(true),
			FromSurface:           new(true),
		})
		if err == nil {
			img = res.Data
		}
	}
	if err != nil {
		return fmt.Errorf("screenshot %s: %w", url, err)
	}
	if err := os.WriteFile(out, img, 0o600); err != nil {
		return err
	}
	return checkPNG(out)
}

// Frame is one screencast image and when it arrived.
type Frame struct {
	Name string
	At   time.Time
}

// ConcatList builds an ffmpeg concat list where each frame lasts until the
// next one and the last until stop. The last file is listed twice because the
// concat demuxer ignores the final entry's duration.
func ConcatList(frames []Frame, stop time.Time) string {
	var b strings.Builder
	for i, f := range frames {
		end := stop
		if i+1 < len(frames) {
			end = frames[i+1].At
		}
		d := max(end.Sub(f.At), 0)
		fmt.Fprintf(&b, "file '%s'\nduration %s\n", f.Name, strconv.FormatFloat(d.Seconds(), 'f', -1, 64))
	}
	if n := len(frames); n > 0 {
		fmt.Fprintf(&b, "file '%s'\n", frames[n-1].Name)
	}
	return b.String()
}

// Encode turns a concat list of frames into an H.264 mp4 of at most width×height.
// Frames are cropped from the top left because headless Chrome pads narrow
// viewports up to its minimum window width, and rounded to even sizes for
// libx264. -fps_mode replaced -vsync, which ffmpeg 9 no longer accepts.
func Encode(ctx context.Context, r execx.Runner, list, out string, width, height int64) error {
	filter := fmt.Sprintf("crop='min(iw,%d)':'min(ih,%d)':0:0,scale=trunc(iw/2)*2:trunc(ih/2)*2", width, height)
	_, stderr, err := r.Run(ctx, nil, "", "ffmpeg", "-y", "-f", "concat", "-safe", "0", "-i", list,
		"-vf", filter, "-fps_mode", "vfr", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", out)
	if err != nil {
		return toolError("ffmpeg", err, stderr)
	}
	return nil
}

// WebRecording screencasts url until stop and encodes the frames to out.
func WebRecording(r execx.Runner, url string, vp Viewport, out string) Recording {
	return func(ctx context.Context, stop <-chan struct{}) error {
		dir, err := os.MkdirTemp("", "sigillum-web-")
		if err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		// Stopping ends the browser, so a page that never loads cannot hold
		// the recorder; frames already written are kept.
		sctx, cancelOnStop := context.WithCancel(ctx)
		defer cancelOnStop()
		go func() {
			select {
			case <-stop:
				cancelOnStop()
			case <-sctx.Done():
			}
		}()
		bctx, cancel := chromedp.NewContext(sctx)
		defer cancel()
		if err := chromedp.Do(bctx, openPage(url, vp)...); err != nil {
			if sctx.Err() != nil {
				return fmt.Errorf("stopped before %s loaded", url)
			}
			return fmt.Errorf("load %s: %w", url, err)
		}
		win, err := chromedp.Call(bctx, browser.GetWindowForTarget, browser.GetWindowForTargetParams{})
		if err != nil {
			return err
		}
		if _, err := chromedp.Call(bctx, browser.SetContentsSize, browser.SetContentsSizeParams{WindowID: win.WindowID, Width: vp.Width, Height: vp.Height}); err != nil {
			return err
		}

		ectx, stopEvents := context.WithCancel(bctx)
		defer stopEvents()
		events := chromedp.Events(ectx, page.ScreencastFrame)
		var (
			mu       sync.Mutex
			frames   []Frame
			writeErr error
		)
		done := make(chan struct{})
		go func() {
			defer close(done)
			for ev, err := range events {
				if err != nil {
					return
				}
				at := time.Now()
				name := fmt.Sprintf("f%05d.jpg", ev.SessionID)
				werr := os.WriteFile(filepath.Join(dir, name), ev.Data, 0o600)
				mu.Lock()
				if werr != nil && writeErr == nil {
					writeErr = werr
				} else if werr == nil {
					frames = append(frames, Frame{Name: name, At: at})
				}
				mu.Unlock()
				// Chrome sends no further frame until this one is acknowledged.
				_, _ = chromedp.Call(ectx, page.ScreencastFrameAck, page.ScreencastFrameAckParams{SessionID: ev.SessionID})
			}
		}()
		if _, err := chromedp.Call(bctx, page.StartScreencast, page.StartScreencastParams{
			Format: page.StartScreencastFormatJpeg, Quality: new(int64(80)), EveryNthFrame: 1,
			MaxWidth: int64(float64(vp.Width) * vp.Scale), MaxHeight: int64(float64(vp.Height) * vp.Scale),
		}); err != nil {
			return fmt.Errorf("start screencast: %w", err)
		}
		<-stop
		stoppedAt := time.Now()
		_, _ = chromedp.Call(bctx, page.StopScreencast, cdp.Empty{})
		stopEvents()
		<-done

		mu.Lock()
		defer mu.Unlock()
		if writeErr != nil {
			return writeErr
		}
		kept := frames[:0]
		for _, f := range frames {
			if !f.At.After(stoppedAt) {
				kept = append(kept, f)
			}
		}
		if len(kept) == 0 {
			return errors.New("the page sent no screencast frames")
		}
		list := filepath.Join(dir, "list.txt")
		if err := os.WriteFile(list, []byte(ConcatList(kept, stoppedAt)), 0o600); err != nil {
			return err
		}
		return Encode(ctx, r, list, out, vp.Width, vp.Height)
	}
}
