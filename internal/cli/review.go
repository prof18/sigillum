package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/paths"
)

// reviewMax caps the list of files `sigillum review` showed to the agent.
const reviewMax = 500

// Frames taken from a recording for review: about one a second, within bounds.
const (
	minReviewFrames = 4
	maxReviewFrames = 12
)

// reviewChecklist is what the agent checks in its own capture before sending.
const reviewChecklist = `Before sending, open every image above and look at it yourself. Check that:
- it shows what the task asked for: the right screen, the requested change, the expected behaviour and data
- nothing is visually off: clipped or overlapping text, misaligned or uneven padding and margins, wrong colours or contrast,
  broken or missing images and icons, glitches or flicker between frames, layout jumps, content hidden under system bars or the keyboard
- it is the fresh build of the current tree, not a stale screen, an error page or a loading spinner
If anything is wrong, do not send. Fix the code, rebuild, capture again and run sigillum review on the new capture.
Send only once the capture shows the change done right.`

func newReview(d Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "review FILE...",
		Short: "Show a capture to the agent before sending: images as they are, recordings as frames",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return usageError{errors.New("give at least one file")}
			}
			var b strings.Builder
			for _, f := range args {
				shown, err := reviewFile(cmd.Context(), d, f)
				if err != nil {
					return fmt.Errorf("%s: %w", f, err)
				}
				fmt.Fprintf(&b, "review %s\n", f)
				for _, s := range shown {
					fmt.Fprintf(&b, "  open %s\n", s)
				}
				if err := markReviewed(d.Paths, f); err != nil {
					return err
				}
			}
			b.WriteString("\n" + reviewChecklist + "\n")
			_, err := fmt.Fprint(d.Stdout, b.String())
			return err
		},
	}
}

// reviewFile returns the images the agent must open to see path.
func reviewFile(ctx context.Context, d Deps, path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("no such file")
		}
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg":
		return []string{path}, nil
	case ".mp4", ".mov":
		return extractFrames(ctx, d.Runner, d.Paths.Captures(), path)
	default:
		return nil, errors.New("unsupported file type (use png, jpg, mp4 or mov)")
	}
}

// extractFrames saves evenly spaced frames of a recording as PNGs under
// outDir/review, so an agent that cannot watch video can still look at it.
func extractFrames(ctx context.Context, r execx.Runner, outDir, path string) ([]string, error) {
	out, stderr, err := r.Run(ctx, nil, "", "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path)
	if err != nil {
		return nil, ffmpegError("ffprobe", err, stderr)
	}
	dur, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || dur <= 0 {
		return nil, errors.New("cannot read video duration")
	}
	n := min(max(int(math.Round(dur)), minReviewFrames), maxReviewFrames)
	if err := os.MkdirAll(filepath.Join(outDir, "review"), 0o700); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(filepath.Join(outDir, "review"), strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))+"-*")
	if err != nil {
		return nil, err
	}
	fps := strconv.FormatFloat(float64(n)/dur, 'f', 6, 64)
	if _, stderr, err := r.Run(ctx, nil, "", "ffmpeg", "-y", "-loglevel", "error", "-i", path,
		"-vf", "fps="+fps+",scale='min(iw,1280)':-2", filepath.Join(dir, "frame-%02d.png")); err != nil {
		return nil, ffmpegError("ffmpeg", err, stderr)
	}
	frames, err := filepath.Glob(filepath.Join(dir, "frame-*.png"))
	if err != nil {
		return nil, err
	}
	if len(frames) == 0 {
		return nil, errors.New("ffmpeg extracted no frames")
	}
	slices.Sort(frames)
	return frames, nil
}

func ffmpegError(tool string, err error, stderr []byte) error {
	var execErr *exec.Error
	if errors.As(err, &execErr) {
		return errors.New("ffmpeg is required: brew install ffmpeg")
	}
	if msg := strings.TrimSpace(string(stderr)); msg != "" {
		return fmt.Errorf("%s: %w: %s", tool, err, msg)
	}
	return fmt.Errorf("%s: %w", tool, err)
}

func reviewedPath(p paths.Paths) string { return filepath.Join(p.State, "captures-reviewed.txt") }

// reviewKey names a file at its current content: a capture written again to
// the same path gets a new size or mtime and needs a new review.
func reviewKey(file string) (string, error) {
	abs, err := absResolved(file)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	return abs + "\t" + strconv.FormatInt(info.Size(), 10) + "\t" + strconv.FormatInt(info.ModTime().UnixNano(), 10), nil
}

// markReviewed records that `sigillum review` showed file to the agent.
func markReviewed(p paths.Paths, file string) error {
	key, err := reviewKey(file)
	if err != nil {
		return err
	}
	abs, _, _ := strings.Cut(key, "\t")
	path := reviewedPath(p)
	if err := os.MkdirAll(p.State, 0o700); err != nil {
		return err
	}
	return lockfile.With(path+".lock", func() error {
		list := slices.DeleteFunc(readLines(path), func(l string) bool {
			a, _, _ := strings.Cut(l, "\t")
			return a == abs
		})
		list = append(list, key)
		if len(list) > reviewMax {
			list = list[len(list)-reviewMax:]
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(strings.Join(list, "\n")+"\n"), 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, path)
	})
}

// wasReviewed reports whether file, as it is now, went through `sigillum review`.
func wasReviewed(p paths.Paths, file string) bool {
	key, err := reviewKey(file)
	if err != nil {
		return false
	}
	return slices.Contains(readLines(reviewedPath(p)), key)
}

// requireReview makes agents look at every file before sending it.
func requireReview(p paths.Paths, files []string) error {
	var missing []string
	for _, f := range files {
		if !wasReviewed(p, f) {
			missing = append(missing, f)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return usageError{fmt.Errorf("not reviewed: %s. Run `sigillum review %s`, open what it prints and check the capture against the task; "+
		"if anything is wrong or looks off, fix it, rebuild and capture again before sending", strings.Join(missing, ", "), strings.Join(missing, " "))}
}

func readLines(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if l := strings.TrimSpace(sc.Text()); l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}
