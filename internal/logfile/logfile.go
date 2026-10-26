// Package logfile provides a size-capped, rotating append-only log writer.
package logfile

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MaxBytes is the default size cap per file before rotation.
const MaxBytes = 5 << 20

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]|\x1b\][^\x07]*\x07`)

// Writer appends to a file and rotates it to path+".1" when it would grow past max.
type Writer struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

// Open opens path for appending, creating it with mode 0600 if needed.
func Open(path string, maxBytes int64) (*Writer, error) {
	w := &Writer{path: path, max: maxBytes}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Writer) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open log %s: %w", w.path, err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("stat log %s: %w", w.path, err)
	}
	w.f, w.size = f, info.Size()
	return nil
}

// Write implements io.Writer.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.size > 0 && w.size+int64(len(p)) > w.max {
		if err := w.f.Close(); err != nil {
			return 0, fmt.Errorf("close log %s: %w", w.path, err)
		}
		if err := os.Rename(w.path, w.path+".1"); err != nil {
			return 0, fmt.Errorf("rotate log %s: %w", w.path, err)
		}
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

// Close closes the underlying file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.f.Close()
}

// Strip removes ANSI CSI and OSC escape sequences.
func Strip(s string) string { return ansi.ReplaceAllString(s, "") }

// Event appends one "<RFC3339> <name> key=value…" line to the log at path,
// creating its directory. Values with spaces are quoted. Errors are ignored:
// logging must never break a command.
func Event(path string, now time.Time, name string, kv ...string) {
	var b strings.Builder
	b.WriteString(now.UTC().Format(time.RFC3339))
	b.WriteByte(' ')
	b.WriteString(name)
	for i := 0; i+1 < len(kv); i += 2 {
		v := kv[i+1]
		if strings.ContainsAny(v, " \t\"=") {
			v = strconv.Quote(v)
		}
		fmt.Fprintf(&b, " %s=%s", kv[i], v)
	}
	b.WriteByte('\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	w, err := Open(path, MaxBytes)
	if err != nil {
		return
	}
	_, _ = w.Write([]byte(Strip(b.String())))
	_ = w.Close()
}
