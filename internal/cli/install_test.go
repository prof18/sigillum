package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallHelpListsAgents(t *testing.T) {
	d, out, _ := testDeps(t)
	if code := Execute(d, []string{"install", "--help"}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	for _, agent := range []string{"claude", "codex", "pi", "hermes"} {
		if !strings.Contains(out.String(), agent) {
			t.Errorf("help lacks %s:\n%s", agent, out)
		}
	}
}

func TestInstallPiUsesExe(t *testing.T) {
	d, _, _ := testDeps(t)
	d.Exe = "/opt/homebrew/bin/sigillum"
	if code := Execute(d, []string{"install", "pi"}); code != ExitOK {
		t.Fatalf("exit = %d, stderr = %v", code, d.Stderr)
	}
	ext, err := os.ReadFile(filepath.Join(d.Paths.Home, ".pi", "agent", "extensions", "sigillum.ts"))
	if err != nil || !bytes.Contains(ext, []byte(`"/opt/homebrew/bin/sigillum"`)) {
		t.Fatalf("extension: %v\n%s", err, ext)
	}
	if code := Execute(d, []string{"uninstall", "pi"}); code != ExitOK {
		t.Fatalf("uninstall exit = %d", code)
	}
}

func TestInstallUnknownAgentIsUsage(t *testing.T) {
	d, _, _ := testDeps(t)
	if code := Execute(d, []string{"install", "cursor"}); code != ExitUsage {
		t.Fatalf("exit = %d", code)
	}
}

type recordRunner struct{ calls []string }

func (r *recordRunner) Run(_ context.Context, _ []string, _, name string, args ...string) ([]byte, []byte, error) {
	r.calls = append(r.calls, strings.Join(append([]string{name}, args...), " "))
	return nil, nil, nil
}

func TestInstallHermesUsesConfiguredBin(t *testing.T) {
	d := sendDeps(t, "[hermes]\nbin = \"/opt/hermes/bin/hermes\"\n", &fakeSender{})
	r := &recordRunner{}
	d.Runner = r
	if code := Execute(d, []string{"install", "hermes"}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if code := Execute(d, []string{"uninstall", "hermes"}); code != ExitOK {
		t.Fatalf("uninstall exit = %d", code)
	}
	want := "/opt/hermes/bin/hermes plugins enable sigillum-inbox\n/opt/hermes/bin/hermes plugins disable sigillum-inbox"
	if strings.Join(r.calls, "\n") != want {
		t.Fatalf("calls = %q", r.calls)
	}
}
