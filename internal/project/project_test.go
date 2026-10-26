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
