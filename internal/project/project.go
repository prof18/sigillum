// Package project describes the git repository a command runs in.
package project

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/prof18/sigillum/internal/execx"
)

// Info describes a repository at its current state.
type Info struct {
	Root, Name, Branch, SHA string
	Dirty                   bool
}

// ErrNotRepo is returned outside a git work tree.
var ErrNotRepo = errors.New("not inside a git repository")

// Resolve inspects the repository containing dir.
func Resolve(ctx context.Context, r execx.Runner, dir string) (Info, error) {
	git := func(args ...string) (string, error) {
		out, _, err := r.Run(ctx, nil, "", "git", append([]string{"-C", dir}, args...)...)
		return strings.TrimSpace(string(out)), err
	}
	root, err := git("rev-parse", "--show-toplevel")
	if err != nil || root == "" {
		return Info{}, ErrNotRepo
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	info := Info{Root: root, Name: filepath.Base(root)}
	info.Branch, _ = git("rev-parse", "--abbrev-ref", "HEAD")
	// A repository without commits has no HEAD; leave the SHA empty.
	info.SHA, _ = git("rev-parse", "--verify", "-q", "HEAD")
	status, err := git("status", "--porcelain")
	if err != nil {
		return Info{}, err
	}
	info.Dirty = status != ""
	return info, nil
}

// TopicName turns a project name into a Telegram topic name: ':' would split a
// "chat:thread" target and an all-digit name would be read as a thread id.
func TopicName(project string) string {
	name := strings.ReplaceAll(project, ":", "-")
	if strings.Trim(name, "0123456789") == "" {
		name = "repo-" + name
	}
	return name
}
