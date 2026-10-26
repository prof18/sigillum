// Package media checks proof files against Telegram's limits and decides how
// each one is sent.
package media

import (
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // register decoders for DecodeConfig
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/prof18/sigillum/internal/execx"
)

// Limits from the Telegram Bot API.
const (
	MaxUploadBytes   = 50 << 20
	MaxPhotoBytes    = 10 << 20
	MaxPhotoSides    = 10000
	MaxPhotoRatio    = 20
	MaxVideoSeconds  = 30
	MaxFilesPerProof = 10
)

// Kind is how a file is sent.
type Kind int

// Kinds of files.
const (
	KindPhoto Kind = iota
	KindVideo
	// KindDocument is an image outside the photo limits, sent as a file.
	KindDocument
)

// File is a checked file ready to send.
type File struct {
	Path string
	Kind Kind
}

var errNoFFmpeg = errors.New("ffmpeg is required: brew install ffmpeg")

// Prepare checks every path and converts .mov files to mp4 in outDir.
func Prepare(ctx context.Context, r execx.Runner, outDir string, paths []string) ([]File, error) {
	files := make([]File, 0, len(paths))
	for _, p := range paths {
		f, err := prepare(ctx, r, outDir, p)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		files = append(files, f)
	}
	return files, nil
}

func prepare(ctx context.Context, r execx.Runner, outDir, path string) (File, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return File{}, errors.New("no such file")
		}
		return File{}, err
	}
	if !info.Mode().IsRegular() {
		return File{}, errors.New("not a regular file")
	}
	if info.Size() > MaxUploadBytes {
		return File{}, errors.New("larger than 50 MB")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg":
		return File{Path: path, Kind: imageKind(path, info.Size())}, nil
	case ".mov":
		if err := os.MkdirAll(outDir, 0o700); err != nil {
			return File{}, err
		}
		// A unique name per conversion: two "demo.mov" files must not share an output.
		reserved, err := os.CreateTemp(outDir, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))+"-*.mp4")
		if err != nil {
			return File{}, err
		}
		out := reserved.Name()
		_ = reserved.Close()
		_, stderr, err := r.Run(ctx, nil, "", "ffmpeg", "-y", "-loglevel", "error", "-i", path,
			"-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", out)
		if err != nil {
			return File{}, toolError(err, stderr)
		}
		if conv, err := os.Stat(out); err != nil {
			return File{}, err
		} else if conv.Size() > MaxUploadBytes {
			return File{}, errors.New("converted video is larger than 50 MB")
		}
		return checkVideo(ctx, r, out)
	case ".mp4":
		return checkVideo(ctx, r, path)
	default:
		return File{}, errors.New("unsupported file type (use png, jpg, mp4 or mov)")
	}
}

func checkVideo(ctx context.Context, r execx.Runner, path string) (File, error) {
	out, stderr, err := r.Run(ctx, nil, "", "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path)
	if err != nil {
		return File{}, toolError(err, stderr)
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return File{}, fmt.Errorf("cannot read video duration: %w", err)
	}
	if secs > MaxVideoSeconds+1 {
		return File{}, fmt.Errorf("video longer than %ds (%.1fs)", MaxVideoSeconds, secs)
	}
	return File{Path: path, Kind: KindVideo}, nil
}

// imageKind returns KindDocument for images Telegram would reject as photos.
func imageKind(path string, size int64) Kind {
	if size > MaxPhotoBytes {
		return KindDocument
	}
	f, err := os.Open(path)
	if err != nil {
		return KindDocument
	}
	defer func() { _ = f.Close() }()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		return KindDocument
	}
	long, short := max(cfg.Width, cfg.Height), min(cfg.Width, cfg.Height)
	if cfg.Width+cfg.Height > MaxPhotoSides || long > MaxPhotoRatio*short {
		return KindDocument
	}
	return KindPhoto
}

func toolError(err error, stderr []byte) error {
	var execErr *exec.Error
	if errors.As(err, &execErr) {
		return errNoFFmpeg
	}
	if msg := strings.TrimSpace(string(stderr)); msg != "" {
		return fmt.Errorf("%w: %s", err, msg)
	}
	return err
}
