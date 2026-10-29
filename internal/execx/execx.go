// Package execx is the seam between sigillum and the processes it runs, so tests
// can replace them.
package execx

import (
	"bytes"
	"context"
	"os/exec"
	"syscall"
)

// Runner runs external commands.
type Runner interface {
	// Run runs name with args, stdin /dev/null, and returns stdout and stderr
	// separately. A non-zero exit is returned as *exec.ExitError together with
	// the captured output. A nil env inherits the current environment.
	Run(ctx context.Context, env []string, dir, name string, args ...string) (stdout, stderr []byte, err error)
}

// OS runs real processes.
type OS struct{}

// Run implements Runner.
func (OS) Run(ctx context.Context, env []string, dir, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = env
	cmd.Dir = dir
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := cmd.Run()
	return out.Bytes(), errOut.Bytes(), err
}

// Detach starts name with args in a session of its own, with no stdin or
// output, and does not wait for it: it outlives the caller. A long-running
// caller still reaps it, so no zombie is left behind.
func Detach(name string, args ...string) error {
	// Never cancelled: the child must outlive whatever started it.
	cmd := exec.CommandContext(context.Background(), name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
