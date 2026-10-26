package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/prof18/sigillum/internal/execx"
)

func gitRepo(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

func TestResolveRepo(t *testing.T) {
	dir := gitRepo(t, "myapp")
	sub := filepath.Join(dir, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	info, err := Resolve(t.Context(), execx.OS{}, sub)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.EvalSymlinks(dir)
	if info.Root != root || info.Name != "myapp" || info.Branch != "main" || len(info.SHA) != 40 || info.Dirty {
		t.Fatalf("info = %+v", info)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err = Resolve(t.Context(), execx.OS{}, dir)
	if err != nil || !info.Dirty {
		t.Fatalf("after untracked file: %+v, %v", info, err)
	}
}

func TestResolveOutsideRepo(t *testing.T) {
	_, err := Resolve(t.Context(), execx.OS{}, t.TempDir())
	if err == nil || err.Error() != "not inside a git repository" {
		t.Fatalf("err = %v", err)
	}
}

func TestTopicName(t *testing.T) {
	cases := map[string]string{"myapp": "myapp", "a:b": "a-b", "2048": "repo-2048", "x:1": "x-1"}
	for in, want := range cases {
		if got := TopicName(in); got != want {
			t.Errorf("TopicName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWorktreeUsesMainRepositoryName(t *testing.T) {
	main := gitRepo(t, "feed-flow")
	wt := filepath.Join(t.TempDir(), "macos-reader-rtl-fix-cb9d2e")
	cmd := exec.CommandContext(t.Context(), "git", "-C", main, "worktree", "add", "-q", "-b", "fix", wt)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("worktree add: %v %s", err, out)
	}
	info, err := Resolve(t.Context(), execx.OS{}, wt)
	if err != nil {
		t.Fatal(err)
	}
	root, _ := filepath.EvalSymlinks(wt)
	if info.Name != "feed-flow" || info.Root != root || info.Branch != "fix" {
		t.Fatalf("info = %+v", info)
	}
}

func git(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func TestBareRepositoryWorktreesShareAName(t *testing.T) {
	src := gitRepo(t, "src")
	bare := filepath.Join(t.TempDir(), "feed-flow.git")
	git(t, "clone", "-q", "--bare", src, bare)
	wt1 := filepath.Join(t.TempDir(), "wt1")
	wt2 := filepath.Join(t.TempDir(), "wt2")
	git(t, "-C", bare, "worktree", "add", "-q", "-b", "a", wt1)
	git(t, "-C", bare, "worktree", "add", "-q", "-b", "b", wt2)
	i1, err1 := Resolve(t.Context(), execx.OS{}, wt1)
	i2, err2 := Resolve(t.Context(), execx.OS{}, wt2)
	if err1 != nil || err2 != nil || i1.Name != "feed-flow" || i2.Name != "feed-flow" || i1.MainRoot != i2.MainRoot {
		t.Fatalf("i1 = %+v (%v), i2 = %+v (%v)", i1, err1, i2, err2)
	}
}

func TestBareRepositoryWithoutGitSuffix(t *testing.T) {
	src := gitRepo(t, "src")
	bare := filepath.Join(t.TempDir(), "repo-bare")
	git(t, "clone", "-q", "--bare", src, bare)
	wt1 := filepath.Join(t.TempDir(), "wt1")
	wt2 := filepath.Join(t.TempDir(), "wt2")
	git(t, "-C", bare, "worktree", "add", "-q", "-b", "a", wt1)
	git(t, "-C", bare, "worktree", "add", "-q", "-b", "b", wt2)
	i1, _ := Resolve(t.Context(), execx.OS{}, wt1)
	i2, _ := Resolve(t.Context(), execx.OS{}, wt2)
	if i1.Name != "repo-bare" || i2.Name != "repo-bare" || i1.MainRoot != i2.MainRoot {
		t.Fatalf("i1 = %+v, i2 = %+v", i1, i2)
	}
}

func TestMainRootIsSharedByWorktrees(t *testing.T) {
	main := gitRepo(t, "feed-flow")
	wt := filepath.Join(t.TempDir(), "task-1")
	git(t, "-C", main, "worktree", "add", "-q", "-b", "t1", wt)
	m1, err := MainRoot(t.Context(), execx.OS{}, main)
	if err != nil {
		t.Fatal(err)
	}
	m2, err := MainRoot(t.Context(), execx.OS{}, wt)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(main)
	if m1 != want || m2 != want {
		t.Fatalf("MainRoot = %q, %q, want %q", m1, m2, want)
	}
}
