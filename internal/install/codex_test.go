package install

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/prof18/sigillum"
)

const foreignHooks = `{
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "command": "bash /tmp/other.sh session",
            "timeout": 10,
            "type": "command"
          }
        ]
      }
    ]
  }
}
`

func parse(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func codexHooks(e Env) string { return filepath.Join(e.Paths.Home, ".codex", "hooks.json") }

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCodexInstallKeepsForeignHooks(t *testing.T) {
	e, _, out := testEnv(t)
	path := codexHooks(e)
	writeTestFile(t, path, foreignHooks)
	original := parse(t, path)

	if err := Codex(e); err != nil {
		t.Fatal(err)
	}
	once, _ := os.ReadFile(path)
	text := string(once)
	for _, want := range []string{"bash /tmp/other.sh session", testBin + " hook session-start --agent codex", testBin + " hook stop --agent codex"} {
		if !strings.Contains(text, want) {
			t.Errorf("hooks.json lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "\n  \"hooks\"") {
		t.Errorf("not two-space indented:\n%s", text)
	}
	if backup, _ := os.ReadFile(path + ".sigillum-backup"); string(backup) != foreignHooks {
		t.Errorf("backup = %q", backup)
	}
	if !exists(t, skillPath(e)) {
		t.Error("skill not written")
	}
	if skill, _ := os.ReadFile(skillPath(e)); string(skill) != string(sigillum.Skill) {
		t.Error("skill differs from the embedded one")
	}
	if !strings.Contains(out.String(), "/hooks") {
		t.Errorf("output = %q", out.String())
	}

	if err := Codex(e); err != nil {
		t.Fatal(err)
	}
	if twice, _ := os.ReadFile(path); string(twice) != string(once) {
		t.Fatalf("second install changed the file:\n%s\n---\n%s", once, twice)
	}

	if err := UninstallCodex(e); err != nil {
		t.Fatal(err)
	}
	if got := parse(t, path); !reflect.DeepEqual(got, original) {
		t.Fatalf("after uninstall = %v, want %v", got, original)
	}
	if exists(t, skillPath(e)) || exists(t, filepath.Dir(skillPath(e))) {
		t.Error("skill not removed")
	}
}

func TestCodexInstallWithoutFile(t *testing.T) {
	e, _, _ := testEnv(t)
	if err := Codex(e); err != nil {
		t.Fatal(err)
	}
	v := parse(t, codexHooks(e))
	hooks := v["hooks"].(map[string]any)
	if len(hooks["SessionStart"].([]any)) != 1 || len(hooks["Stop"].([]any)) != 1 {
		t.Fatalf("hooks = %v", hooks)
	}
	if exists(t, codexHooks(e)+".sigillum-backup") {
		t.Error("backup written for a file that did not exist")
	}
	if !CodexInstalled(e) {
		t.Error("CodexInstalled = false")
	}
	if err := UninstallCodex(e); err != nil {
		t.Fatal(err)
	}
	if CodexInstalled(e) {
		t.Error("CodexInstalled after uninstall")
	}
}

func TestCodexQuotesBinaryPath(t *testing.T) {
	e, _, _ := testEnv(t)
	e.Bin = "/Users/x/my tools/sigillum"
	if err := Codex(e); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(codexHooks(e))
	if !strings.Contains(string(data), `'/Users/x/my tools/sigillum' hook stop --agent codex`) {
		t.Fatalf("hooks.json:\n%s", data)
	}
	if !CodexInstalled(e) {
		t.Fatal("quoted hooks not recognised as installed")
	}
	if err := Codex(e); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(codexHooks(e)); string(again) != string(data) {
		t.Fatalf("reinstall duplicated quoted hooks:\n%s", again)
	}
	if err := UninstallCodex(e); err != nil {
		t.Fatal(err)
	}
	if CodexInstalled(e) {
		t.Fatal("quoted hooks left after uninstall")
	}
}

func TestCodexInstallFollowsSymlinkedHooks(t *testing.T) {
	e, _, _ := testEnv(t)
	target := filepath.Join(e.Paths.Home, "dotfiles", "codex-hooks.json")
	writeTestFile(t, target, foreignHooks)
	if err := os.MkdirAll(filepath.Dir(codexHooks(e)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, codexHooks(e)); err != nil {
		t.Fatal(err)
	}
	if err := Codex(e); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(codexHooks(e)); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("hooks.json is no longer a symlink: %v", err)
	}
	if data, _ := os.ReadFile(target); !strings.Contains(string(data), "hook stop --agent codex") {
		t.Fatalf("target not updated:\n%s", data)
	}
}
