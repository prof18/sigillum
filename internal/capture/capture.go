// Package capture takes screenshots and short recordings of iOS simulators,
// Android devices and web pages.
package capture

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Platforms.
const (
	IOS     = "ios"
	Android = "android"
	Web     = "web"
)

// MaxVideoSeconds caps every recording.
const MaxVideoSeconds = 30

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// NewOut reserves a new file in dir named <platform>-<UTC time>-<6 hex>.<ext>.
// src defaults to crypto/rand.
func NewOut(dir, platform, ext string, now time.Time, src io.Reader) (string, error) {
	if src == nil {
		src = rand.Reader
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	stamp := now.UTC().Format("20060102T150405Z")
	for range 10 {
		b := make([]byte, 3)
		if _, err := io.ReadFull(src, b); err != nil {
			return "", fmt.Errorf("output name randomness: %w", err)
		}
		path := filepath.Join(dir, fmt.Sprintf("%s-%s-%s.%s", platform, stamp, hex.EncodeToString(b), ext))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return path, f.Close()
	}
	return "", fmt.Errorf("cannot reserve an output name in %s", dir)
}

// Out returns out as an absolute path, or reserves a default name in dir when out is empty.
func Out(out, dir, platform, ext string, now time.Time) (string, error) {
	if out == "" {
		return NewOut(dir, platform, ext, now, nil)
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return "", err
	}
	return abs, os.MkdirAll(filepath.Dir(abs), 0o700)
}

// checkPNG fails unless path holds a PNG.
func checkPNG(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(pngSignature))
	if _, err := io.ReadFull(f, head); err != nil || !bytes.Equal(head, pngSignature) {
		return fmt.Errorf("%s is not a PNG", path)
	}
	return nil
}

// toolError names a missing tool and adds the tool's stderr to its error.
func toolError(name string, err error, stderr []byte) error {
	var execErr *exec.Error
	if errors.As(err, &execErr) {
		return fmt.Errorf("%s not found on PATH", name)
	}
	if msg := strings.TrimSpace(string(stderr)); msg != "" {
		return fmt.Errorf("%s: %w: %s", name, err, msg)
	}
	return fmt.Errorf("%s: %w", name, err)
}
