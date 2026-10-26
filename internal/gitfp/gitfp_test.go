package gitfp

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/prof18/sigillum/internal/execx"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func compute(t *testing.T, root string) string {
	t.Helper()
	fp, err := Compute(t.Context(), execx.OS{}, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(fp) < 40 {
		t.Fatalf("fingerprint = %q", fp)
	}
	return fp
}

func repo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	git(t, root, "init", "-q", "-b", "main")
	write(t, filepath.Join(root, ".gitignore"), "build/\n")
	write(t, filepath.Join(root, "app.txt"), "one\n")
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "init")
	return root
}

func TestFingerprintFollowsWorkingTree(t *testing.T) {
	root := repo(t)
	index := filepath.Join(root, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}

	base := compute(t, root)
	if again := compute(t, root); again != base {
		t.Fatalf("not stable: %s then %s", base, again)
	}

	write(t, filepath.Join(root, "app.txt"), "two\n")
	edited := compute(t, root)
	if edited == base {
		t.Fatal("editing a tracked file did not change the fingerprint")
	}

	write(t, filepath.Join(root, "new.txt"), "new\n")
	added := compute(t, root)
	if added == edited {
		t.Fatal("adding an untracked file did not change the fingerprint")
	}

	if err := os.MkdirAll(filepath.Join(root, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "build", "out.bin"), "ignored\n")
	if got := compute(t, root); got != added {
		t.Fatal("touching an ignored file changed the fingerprint")
	}

	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("the real index changed")
	}

	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "change")
	if got := compute(t, root); got != added {
		t.Fatal("committing the same changes changed the fingerprint")
	}
}

func TestFingerprintWithoutCommits(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init", "-q", "-b", "main")
	empty := compute(t, root)
	write(t, filepath.Join(root, "a.txt"), "a\n")
	if compute(t, root) == empty {
		t.Fatal("adding a file to a repo without commits did not change the fingerprint")
	}
	if _, err := os.Stat(filepath.Join(root, ".git", "index")); !os.IsNotExist(err) {
		t.Fatalf("the real index was created: %v", err)
	}
}

func TestFingerprintOutsideRepo(t *testing.T) {
	if _, err := Compute(t.Context(), execx.OS{}, t.TempDir()); err == nil {
		t.Fatal("expected an error outside a repository")
	}
}

func TestFingerprintSeesAssumeUnchangedEdits(t *testing.T) {
	root := repo(t)
	git(t, root, "update-index", "--assume-unchanged", "app.txt")
	base := compute(t, root)
	write(t, filepath.Join(root, "app.txt"), "edited behind the bit\n")
	if compute(t, root) == base {
		t.Fatal("an edit to an assume-unchanged file did not change the fingerprint")
	}
}
