package install

import (
	"reflect"
	"strings"
	"testing"
)

func TestClaudeInstallArgv(t *testing.T) {
	for _, tt := range []struct{ source, want string }{
		{"", "prof18/sigillum"},
		{"/src/sigillum", "/src/sigillum"},
	} {
		e, r, _ := testEnv(t)
		if err := Claude(e, tt.source); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"claude plugin marketplace add " + tt.want,
			"claude plugin install sigillum@sigillum --scope user",
		}
		if !reflect.DeepEqual(r.calls, want) {
			t.Fatalf("calls = %q", r.calls)
		}
	}
}

func TestClaudeUninstallArgv(t *testing.T) {
	e, r, _ := testEnv(t)
	if err := UninstallClaude(e); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"claude plugin uninstall sigillum@sigillum --scope user",
		"claude plugin marketplace remove sigillum",
	}
	if !reflect.DeepEqual(r.calls, want) {
		t.Fatalf("calls = %q", r.calls)
	}
}

func TestClaudeFailureStops(t *testing.T) {
	e, r, _ := testEnv(t)
	r.failOn = "marketplace add"
	err := Claude(e, "")
	if err == nil || !strings.Contains(err.Error(), "boom: marketplace add") {
		t.Fatalf("err = %v", err)
	}
	if len(r.calls) != 1 {
		t.Fatalf("kept going: %q", r.calls)
	}
}
