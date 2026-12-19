package cli

import (
	"context"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/proof"
	"github.com/prof18/sigillum/internal/transport"
)

// PickedUpReaction is the reaction a reply gets once an agent has received it.
const PickedUpReaction = "👀"

// ResolvedInChatReaction goes on a proof the user answered in the agent's chat
// instead of on Telegram, so the topic shows nothing is waiting on it.
const ResolvedInChatReaction = "👌"

// ackReplies reacts to each written reply so the user can see it reached the
// agent. It is best effort: a failure is logged and never blocks the agent.
func ackReplies(ctx context.Context, d Deps, cfg config.Config, project string, entries []inbox.Entry) {
	sender, err := d.newSender(cfg, project, "")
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

// reactToProof reacts to the first message of a proof. Best effort, like ackReplies.
func reactToProof(ctx context.Context, d Deps, cfg config.Config, rec proof.Record, emoji string) {
	if len(rec.MessageIDs) == 0 {
		return
	}
	sender, err := d.newSender(cfg, rec.Project, rec.RepoRoot)
	if err != nil {
		logfile.Event(d.Paths.Log(), d.Now(), "react-failed", "proof", rec.ID, "error", err.Error())
		return
	}
	reactor, ok := sender.(transport.Reactor)
	if !ok {
		return
	}
	if err := reactor.React(ctx, rec.MessageIDs[0], emoji); err != nil {
		logfile.Event(d.Paths.Log(), d.Now(), "react-failed", "proof", rec.ID, "message", rec.MessageIDs[0], "error", err.Error())
	}
}
