// Package gitfp fingerprints a repository's working tree content.
package gitfp

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/prof18/sigillum/internal/execx"
)

// Compute returns the git tree id of root's working tree: tracked and
// untracked non-ignored files, independent of commits, so committing after
// sending proof is not a new change. It hashes into a temporary index and
// never touches the real one.
func Compute(ctx context.Context, r execx.Runner, root string) (string, error) {
	dir, err := os.MkdirTemp("", "sigillum-fp-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	// Left absent unless copied: git builds a fresh index for a missing path
	// but rejects an empty file.
	idx := filepath.Join(dir, "index")

	out, _, err := r.Run(ctx, nil, "", "git", "-C", root, "rev-parse", "--git-path", "index")
	if err != nil {
		return "", fmt.Errorf("not a git repository: %s", root)
	}
	realIdx := strings.TrimSpace(string(out))
	if !filepath.IsAbs(realIdx) {
		realIdx = filepath.Join(root, realIdx)
	}
	// Starting from the real index lets git reuse its stat cache.
	if err := copyFile(realIdx, idx); err != nil && !os.IsNotExist(err) {
		return "", err
	}

	env := append(os.Environ(), "GIT_INDEX_FILE="+idx)
	if err := clearAssumeUnchanged(ctx, r, env, root); err != nil {
		return "", err
	}
	if _, stderr, err := r.Run(ctx, env, "", "git", "-C", root, "add", "-A"); err != nil {
		return "", fmt.Errorf("git add: %w: %s", err, strings.TrimSpace(string(stderr)))
	}
	out, stderr, err := r.Run(ctx, env, "", "git", "-C", root, "write-tree")
	if err != nil {
		return "", fmt.Errorf("git write-tree: %w: %s", err, strings.TrimSpace(string(stderr)))
	}
	return strings.TrimSpace(string(out)), nil
}

// clearAssumeUnchanged drops assume-unchanged bits copied from the real index:
// git add skips files carrying them, which would hide their edits.
func clearAssumeUnchanged(ctx context.Context, r execx.Runner, env []string, root string) error {
	out, stderr, err := r.Run(ctx, env, "", "git", "-C", root, "ls-files", "-v", "-z")
	if err != nil {
		return fmt.Errorf("git ls-files: %w: %s", err, strings.TrimSpace(string(stderr)))
	}
	var marked []string
	for entry := range strings.SplitSeq(string(out), "\x00") {
		// "-v" tags assume-unchanged entries with a lowercase letter.
		if len(entry) > 2 && entry[0] >= 'a' && entry[0] <= 'z' {
			marked = append(marked, entry[2:])
		}
	}
	for len(marked) > 0 {
		n := min(len(marked), 500)
		args := append([]string{"-C", root, "update-index", "--no-assume-unchanged", "--"}, marked[:n]...)
		if _, stderr, err := r.Run(ctx, env, "", "git", args...); err != nil {
			return fmt.Errorf("git update-index: %w: %s", err, strings.TrimSpace(string(stderr)))
		}
		marked = marked[n:]
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	// git trusts cached stat data only for files older than the index file
	// ("racy git"); a fresh mtime on the copy would hide same-second edits.
	info, err := in.Stat()
	if err != nil {
		return err
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}
