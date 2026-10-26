package cli

import "testing"

func TestSkipNeedsReason(t *testing.T) {
	d := hookDeps(t, "")
	for _, args := range [][]string{{"skip"}, {"skip", "  "}} {
		if code := Execute(d, append(args, "--dir", gitInit(t))); code != ExitUsage {
			t.Fatalf("%q: exit = %d", args, code)
		}
	}
}

func TestSkipOutsideRepoErrors(t *testing.T) {
	d := hookDeps(t, "")
	if code := Execute(d, []string{"skip", "docs", "--dir", t.TempDir()}); code != ExitErr {
		t.Fatalf("exit = %d", code)
	}
}
