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
	// MainRoot identifies the repository across its worktrees: the main
	// checkout's root, or the bare or submodule git dir when there is none.
	MainRoot string
	Dirty    bool
}

// ErrNotRepo is returned outside a git work tree.
var ErrNotRepo = errors.New("not inside a git repository")

// Resolve inspects the repository containing dir.
func Resolve(ctx context.Context, r execx.Runner, dir string) (Info, error) {
	git := func(args ...string) (string, error) {
		out, _, err := r.Run(ctx, nil, "", "git", append([]string{"-C", dir}, args...)...)
		return strings.TrimSpace(string(out)), err
	}
	root, err := Root(ctx, r, dir)
	if err != nil {
		return Info{}, err
	}
	mainRoot, name := mainIdentity(ctx, r, dir, root)
	info := Info{Root: root, Name: name, MainRoot: mainRoot}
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

// Root returns the top level of the repository containing dir, with symlinks
// resolved.
func Root(ctx context.Context, r execx.Runner, dir string) (string, error) {
	out, _, err := r.Run(ctx, nil, "", "git", "-C", dir, "rev-parse", "--show-toplevel")
	root := strings.TrimSpace(string(out))
	if err != nil || root == "" {
		return "", ErrNotRepo
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return root, nil
}

// MainRoot returns the identity shared by every worktree of the repository
// containing dir (see Info.MainRoot).
func MainRoot(ctx context.Context, r execx.Runner, dir string) (string, error) {
	root, err := Root(ctx, r, dir)
	if err != nil {
		return "", err
	}
	mainRoot, _ := mainIdentity(ctx, r, dir, root)
	return mainRoot, nil
}

// mainIdentity names the project after its main repository, so every worktree
// (an agent's .claude/worktrees/<task>, a `git worktree add` checkout) shares
// one project, one Telegram topic and one capture memory.
func mainIdentity(ctx context.Context, r execx.Runner, dir, root string) (mainRoot, name string) {
	out, _, err := r.Run(ctx, nil, "", "git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	common := filepath.Clean(strings.TrimSpace(string(out)))
	if err != nil || common == "." {
		return root, filepath.Base(root)
	}
	if resolved, err := filepath.EvalSymlinks(common); err == nil {
		common = resolved
	}
	base := filepath.Base(common)
	switch {
	case base == ".git":
		return filepath.Dir(common), filepath.Base(filepath.Dir(common))
	case strings.Contains(common, string(filepath.Separator)+filepath.Join(".git", "modules")+string(filepath.Separator)):
		// A submodule: its git dir lives in the superproject's .git/modules/<name>.
		return common, base
	default:
		// A bare repository (or a separate git dir), whatever its name: every
		// worktree points at it, so it is the identity.
		return common, strings.TrimSuffix(base, ".git")
	}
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
