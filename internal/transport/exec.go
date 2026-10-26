package transport

import (
	"context"
	"fmt"
	"strings"

	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/media"
)

// Exec runs a user command once per file. It has no topics and no message ids.
type Exec struct {
	Command []string
	Project string
	Runner  execx.Runner
}

// CreateTopic implements Sender; exec has no topics.
func (*Exec) CreateTopic(context.Context, string) (string, error) { return "", nil }

// Send implements Sender.
func (e *Exec) Send(ctx context.Context, _ string, files []media.File, caption string) (Result, error) {
	for _, f := range files {
		argv := make([]string, len(e.Command))
		for i, a := range e.Command {
			a = strings.ReplaceAll(a, "{file}", f.Path)
			a = strings.ReplaceAll(a, "{caption}", caption)
			argv[i] = strings.ReplaceAll(a, "{project}", e.Project)
		}
		if _, stderr, err := e.Runner.Run(ctx, nil, "", argv[0], argv[1:]...); err != nil {
			return Result{}, fmt.Errorf("exec %s: %w: %s", argv[0], err, strings.TrimSpace(string(stderr)))
		}
	}
	return Result{}, nil
}
