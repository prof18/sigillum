// Package hook decides whether an agent may finish its task, and parses what
// agents pass to their hooks.
package hook

import (
	"fmt"

	"github.com/prof18/sigillum/internal/session"
)

// BlockReason is the exact message an agent sees when stopped; the %s are the
// repo root, the agent, the session id and the capture memory line.
const BlockReason = "sigillum: this task changed files in %s and no proof was sent.\n" +
	"Decide whether the change is visible to a user of the app (screens, layout, copy, flows, behaviour you can see). Logic, data or API changes count when they change what the app shows.\n" +
	"- Visible: build and run the real app, capture it with `sigillum capture` or `sigillum record`, then run:\n" +
	"  sigillum send <files> --summary \"<what changed, one line>\" --agent %s --session %s\n" +
	"- Not visible (refactor, tests, docs, tooling, backend-only): run\n" +
	"  sigillum skip \"<reason>\"\n" +
	"- Only if the whole repository has no user interface at all (a CLI, a library, a server with no app in the repo): run\n" +
	"  sigillum skip --no-ui \"<reason>\"\n" +
	"  and sigillum stops asking for proof here. Never use it for an app whose current change is just not visible: use plain skip.\n" +
	"%s"

// Input is everything Decide needs; the caller loads the state.
type Input struct {
	Enabled                    bool
	Agent, SessionID, Root, FP string
	Session                    session.Session
	HasSession                 bool
	Repo                       session.Repo
	MemoryLine                 string
}

// Decision says whether to block and which session state to save.
type Decision struct {
	Block  bool
	Reason string
	// Save asks the caller to store Session.
	Save    bool
	Session session.Session
	// Unanswered marks a change that was blocked before and is let through.
	Unanswered bool
}

// Decide applies the rules in order; the first that matches wins.
func Decide(in Input) Decision {
	switch {
	case !in.Enabled:
		return Decision{}
	case !in.HasSession:
		return Decision{Save: true, Session: session.Session{
			Agent: in.Agent, SessionID: in.SessionID, Root: in.Root, Baseline: in.FP,
		}}
	case in.FP == in.Session.Baseline, in.Repo.IsCleared(in.FP):
		return Decision{}
	case in.Session.IsBlocked(in.FP):
		// One block per change: the agent was told once, never trap it in a loop.
		return Decision{Unanswered: true}
	}
	s := in.Session
	s.Block(in.FP)
	return Decision{Block: true, Reason: Reason(in.Root, in.Agent, in.SessionID, in.MemoryLine), Save: true, Session: s}
}

// Reason fills BlockReason.
func Reason(root, agent, sessionID, memoryLine string) string {
	last := ""
	if memoryLine != "" {
		last = "Last capture that worked here: " + memoryLine
	}
	return fmt.Sprintf(BlockReason, root, agent, sessionID, last)
}
