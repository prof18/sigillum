package transport

import (
	"context"

	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/media"
)

// Local keeps proof on this Mac for the agent to show in its chat. It has no
// topics and no message ids.
type Local struct {
	Open   bool
	Runner execx.Runner
}

// CreateTopic implements Sender; local has no topics.
func (*Local) CreateTopic(context.Context, string) (string, error) { return "", nil }

// Send implements Sender. A file that does not open keeps the proof: the agent
// still shows its path.
func (l *Local) Send(ctx context.Context, _ string, files []media.File, _ string) (Result, error) {
	if !l.Open {
		return Result{}, nil
	}
	for _, f := range files {
		_, _, _ = l.Runner.Run(ctx, nil, "", "/usr/bin/open", f.Path)
	}
	return Result{}, nil
}
