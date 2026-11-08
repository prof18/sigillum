package sigillum

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestSkillFrontmatterAndCommands(t *testing.T) {
	text := string(Skill)
	if !strings.HasPrefix(text, "---\n") || !strings.Contains(text, "\nname: sigillum\n") {
		t.Fatalf("frontmatter lacks name: sigillum:\n%.200s", text)
	}
	for _, cmd := range []string{"sigillum inbox", "sigillum send", "sigillum wait", "sigillum skip", "sigillum capture suggest"} {
		if !strings.Contains(text, cmd) {
			t.Errorf("skill lacks %q", cmd)
		}
	}
}

func TestPiExtensionEmbedded(t *testing.T) {
	for _, want := range []string{"agent_before_settle", `customType: "sigillum"`, PiBinPlaceholder} {
		if !bytes.Contains(PiExtension, []byte(want)) {
			t.Errorf("embedded Pi extension lacks %q", want)
		}
	}
}

func TestClaudeHooks(t *testing.T) {
	var f struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Type    string `json:"type"`
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	readJSON(t, "hooks/hooks.json", &f)
	for event, want := range map[string]string{
		"SessionStart":     "sigillum hook session-start --agent claude",
		"Stop":             "sigillum hook stop --agent claude",
		"UserPromptSubmit": "sigillum hook prompt --agent claude",
	} {
		groups := f.Hooks[event]
		if len(groups) != 1 || len(groups[0].Hooks) != 1 {
			t.Fatalf("%s: %+v", event, groups)
		}
		h := groups[0].Hooks[0]
		if h.Type != "command" || h.Command != want || h.Timeout != 15 {
			t.Errorf("%s: %+v", event, h)
		}
	}
}

func TestManifestsAgree(t *testing.T) {
	var plugin struct{ Name, Version string }
	var market struct {
		Name    string
		Plugins []struct{ Name, Source, Version string }
	}
	readJSON(t, ".claude-plugin/plugin.json", &plugin)
	readJSON(t, ".claude-plugin/marketplace.json", &market)
	if plugin.Name != "sigillum" || market.Name != "sigillum" || len(market.Plugins) != 1 {
		t.Fatalf("plugin = %+v, marketplace = %+v", plugin, market)
	}
	if p := market.Plugins[0]; p.Name != plugin.Name || p.Source != "./" || p.Version != plugin.Version {
		t.Fatalf("marketplace plugin = %+v, plugin = %+v", p, plugin)
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}
