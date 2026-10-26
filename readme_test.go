package sigillum_test

import (
	"os"
	"strings"
	"testing"

	"github.com/prof18/sigillum/internal/cli"
)

func TestReadmeListsEveryCommand(t *testing.T) {
	data, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	start := strings.Index(text, "\n## Commands\n")
	if start < 0 {
		t.Fatal("README has no ## Commands section")
	}
	section := text[start+1:]
	if end := strings.Index(section[len("## Commands\n"):], "\n## "); end >= 0 {
		section = section[:len("## Commands\n")+end]
	}
	for _, c := range cli.NewRoot(cli.Deps{}).Commands() {
		if c.Hidden {
			continue
		}
		if !strings.Contains(section, "`sigillum "+c.Name()) {
			t.Errorf("README ## Commands lacks sigillum %s", c.Name())
		}
	}
	// Split so the release guard grep for home paths does not match this test.
	if strings.Contains(text, "/Use"+"rs/") {
		t.Error("README contains a path under a home directory")
	}
}
