package install

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/prof18/sigillum/internal/paths"
)

type fakeRunner struct {
	calls  []string
	failOn string
}

func (f *fakeRunner) Run(_ context.Context, _ []string, _, name string, args ...string) ([]byte, []byte, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	f.calls = append(f.calls, call)
	if f.failOn != "" && strings.Contains(call, f.failOn) {
		return nil, []byte("boom: " + f.failOn), errors.New("exit status 1")
	}
	return nil, nil, nil
}

const testBin = "/opt/homebrew/bin/sigillum"

func testEnv(t *testing.T) (Env, *fakeRunner, *bytes.Buffer) {
	t.Helper()
	r := &fakeRunner{}
	var out bytes.Buffer
	return Env{Paths: paths.New(t.TempDir(), func(string) string { return "" }), Runner: r, Bin: testBin, Out: &out}, r, &out
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	return err == nil
}
