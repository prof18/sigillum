package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The release script sets the version with -ldflags -X; this keeps the
// variable path in script/release.sh honest.
func TestVersionFromLdflags(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	bin := filepath.Join(t.TempDir(), "sigillum")
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath",
		"-ldflags", "-s -w -X github.com/prof18/sigillum/internal/cli.version=9.9.9-test",
		"-o", bin, "github.com/prof18/sigillum/cmd/sigillum")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	// The binary prunes its state dir on every run: keep it off the real HOME.
	home := t.TempDir()
	run := exec.CommandContext(t.Context(), bin, "version")
	run.Env = append(os.Environ(), "HOME="+home,
		"SIGILLUM_CONFIG="+filepath.Join(home, "config.toml"),
		"SIGILLUM_STATE_DIR="+filepath.Join(home, "state"))
	out, err := run.Output()
	if err != nil || string(out) != "sigillum 9.9.9-test\n" {
		t.Fatalf("version = %q %v", out, err)
	}
}
