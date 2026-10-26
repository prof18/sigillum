package cli

import (
	"bytes"
	"testing"
	"time"

	"github.com/prof18/sigillum/internal/paths"
)

// testDeps builds Deps rooted in a temp HOME with captured output.
func testDeps(t *testing.T) (Deps, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	var out, errOut bytes.Buffer
	d := Deps{
		Paths:  paths.New(t.TempDir(), func(string) string { return "" }),
		Stdout: &out,
		Stderr: &errOut,
		Stdin:  bytes.NewReader(nil),
		Now:    func() time.Time { return time.Date(2026, 10, 26, 10, 15, 0, 0, time.UTC) },
	}
	return d, &out, &errOut
}

func TestVersion(t *testing.T) {
	d, out, _ := testDeps(t)
	if code := Execute(d, []string{"version"}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if out.String() != "sigillum dev\n" {
		t.Fatalf("stdout = %q", out.String())
	}
}

func TestUnknownCommandIsUsageError(t *testing.T) {
	d, _, errOut := testDeps(t)
	if code := Execute(d, []string{"frobnicate"}); code != ExitUsage {
		t.Fatalf("exit = %d, stderr = %q", code, errOut.String())
	}
}
