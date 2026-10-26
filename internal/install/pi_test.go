package install

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/prof18/sigillum"
)

func piExtension(e Env) string {
	return filepath.Join(e.Paths.Home, ".pi", "agent", "extensions", "sigillum.ts")
}

func TestPiInstall(t *testing.T) {
	e, _, _ := testEnv(t)
	if err := Pi(e); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(piExtension(e))
	if err != nil {
		t.Fatal(err)
	}
	want := bytes.ReplaceAll(sigillum.PiExtension, []byte(sigillum.PiBinPlaceholder), []byte(testBin))
	if !bytes.Equal(got, want) || bytes.Contains(got, []byte(sigillum.PiBinPlaceholder)) {
		t.Fatalf("extension:\n%s", got)
	}
	if !exists(t, skillPath(e)) {
		t.Fatal("skill not written to ~/.agents/skills (read by Pi)")
	}
	if err := UninstallPi(e); err != nil {
		t.Fatal(err)
	}
	if exists(t, piExtension(e)) || exists(t, skillPath(e)) {
		t.Fatal("uninstall left files")
	}
}

func TestSharedSkillOutlivesFirstUninstall(t *testing.T) {
	type step struct {
		name string
		fn   func(Env) error
	}
	codex, pi := step{"codex", UninstallCodex}, step{"pi", UninstallPi}
	for _, order := range [][]step{{codex, pi}, {pi, codex}} {
		t.Run(order[0].name+"-first", func(t *testing.T) {
			e, _, _ := testEnv(t)
			if err := Codex(e); err != nil {
				t.Fatal(err)
			}
			if err := Pi(e); err != nil {
				t.Fatal(err)
			}
			if err := order[0].fn(e); err != nil {
				t.Fatal(err)
			}
			if !exists(t, skillPath(e)) {
				t.Fatal("skill removed while the other agent still uses it")
			}
			if err := order[1].fn(e); err != nil {
				t.Fatal(err)
			}
			if exists(t, skillPath(e)) {
				t.Fatal("skill left after both uninstalls")
			}
		})
	}
}

func TestPiQuotesBinaryPath(t *testing.T) {
	e, _, _ := testEnv(t)
	e.Bin = `/opt/a"b\c/sigillum`
	if err := Pi(e); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(piExtension(e))
	if !bytes.Contains(got, []byte(`?? "/opt/a\"b\\c/sigillum";`)) {
		t.Fatalf("extension:\n%s", got)
	}
}

func TestForeignFilesAreLeftAlone(t *testing.T) {
	e, _, _ := testEnv(t)
	writeTestFile(t, skillPath(e), "---\nname: someone-else\n---\nmine\n")
	writeTestFile(t, piExtension(e), "export default function () {}\n")
	if err := Pi(e); err == nil {
		t.Fatal("installed over foreign files")
	}
	if err := UninstallPi(e); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{skillPath(e), piExtension(e)} {
		data, err := os.ReadFile(path)
		if err != nil || bytes.Contains(data, []byte("sigillum")) {
			t.Fatalf("%s changed: %v %q", path, err, data)
		}
	}
}
