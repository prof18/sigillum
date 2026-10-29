package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prof18/sigillum"
)

func TestHermesInstallAndUninstall(t *testing.T) {
	e, r, out := testEnv(t)
	if err := Hermes(e, "/opt/hermes/bin/hermes"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.Paths.Home, ".hermes", "plugins", "sigillum-inbox")
	code := bytes.ReplaceAll(sigillum.HermesPluginInit, []byte(`"@SIGILLUM_BIN@"`), []byte(`"`+e.Bin+`"`))
	if bytes.Equal(code, sigillum.HermesPluginInit) || e.Bin == "" {
		t.Fatal("the plugin has no binary placeholder")
	}
	for name, want := range map[string][]byte{"plugin.yaml": sigillum.HermesPluginYAML, "__init__.py": code} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(got, want) || len(want) == 0 {
			t.Fatalf("%s: %v (%d bytes, want %d)", name, err, len(got), len(want))
		}
	}
	if strings.Join(r.calls, "\n") != "/opt/hermes/bin/hermes plugins enable sigillum-inbox" {
		t.Fatalf("calls = %q", r.calls)
	}
	if !strings.Contains(out.String(), "Restart the Hermes gateway to load the plugin.") {
		t.Fatalf("out = %q", out.String())
	}

	r.calls = nil
	if err := UninstallHermes(e, "hermes"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(r.calls, "\n") != "hermes plugins disable sigillum-inbox" {
		t.Fatalf("calls = %q", r.calls)
	}
	if exists(t, dir) {
		t.Fatal("plugin dir left behind")
	}
}

func TestHermesEnableFailure(t *testing.T) {
	e, r, _ := testEnv(t)
	r.failOn = "enable"
	if err := Hermes(e, "hermes"); err == nil || !strings.Contains(err.Error(), "boom: enable") {
		t.Fatalf("err = %v", err)
	}
}
