package cli

import (
	"context"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/transport"
)

// PickedUpReaction is the reaction a reply gets once an agent has received it.
const PickedUpReaction = "👀"

// ackReplies reacts to each written reply so the user can see it reached the
// agent. It is best effort: a failure is logged and never blocks the agent.
func ackReplies(ctx context.Context, d Deps, cfg config.Config, project string, entries []inbox.Entry) {
	sender, err := d.newSender(cfg, project)
	if err != nil {
		logfile.Event(d.Paths.Log(), d.Now(), "ack-failed", "project", project, "error", err.Error())
		return
	}
	reactor, ok := sender.(transport.Reactor)
	if !ok {
		return
	}
	for _, e := range entries {
		if e.MessageID == "" || e.Reaction != "" {
			continue
		}
		if err := reactor.React(ctx, e.MessageID, PickedUpReaction); err != nil {
			logfile.Event(d.Paths.Log(), d.Now(), "ack-failed", "proof", e.ProofID, "message", e.MessageID, "error", err.Error())
		}
	}
}
