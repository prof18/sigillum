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
	"- Visible: build and run the real app, capture it with `sigillum capture` or `sigillum record`, then run `sigillum review <files>` and look at what it prints yourself.\n" +
	"  If the capture does not show what the task asked for, or anything looks off (clipped text, wrong padding or alignment, glitches, broken images), do not send: fix it, rebuild, capture and review again. Once it is right, run:\n" +
	"  sigillum send <files> --platforms <every affected platform> --summary \"<what changed, one line>\" --agent %s --session %s\n" +
	"  When the change affects several platforms (for example shared code, or edits on Android, iOS and desktop), capture every one of them and send them all in that one send: one platform is not proof for the others.\n" +
	"- Not visible (refactor, tests, docs, tooling, backend-only): run\n" +
	"  sigillum skip \"<reason>\"\n" +
	"- Only if the whole repository has no user interface at all (a CLI, a library, a server with no app in the repo): run\n" +
	"  sigillum skip --no-ui \"<reason>\"\n" +
	"  and sigillum stops asking for proof here. Never use it for an app whose current change is just not visible: use plain skip.\n" +
	"%s"

// WaitReason is the message an agent sees when it sent proof but never started
// `sigillum wait`; the %s are the proof id and the agent's wait instruction.
const WaitReason = "sigillum: you sent proof %s but did not start `sigillum wait`, so the user's reply would not reach you.\n" +
	"%s\n" +
	"Then act on its answer as the sigillum skill says."

// waitKey marks, in Session.Blocked, a proof the agent was told to wait for.
func waitKey(proofID string) string { return "wait:" + proofID }

// Input is everything Decide needs; the caller loads the state.
type Input struct {
	Enabled                    bool
	Agent, SessionID, Root, FP string
	Session                    session.Session
	HasSession                 bool
	Repo                       session.Repo
	MemoryLine                 string
	// UnwaitedProof is the session's recent proof no wait was started for.
	UnwaitedProof string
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

// Decide asks for proof of an unproven change first; with none to ask for,
// it asks once per proof for the wait the agent skipped.
func Decide(in Input) Decision {
	dec := decideProof(in)
	if dec.Block || !in.Enabled || in.UnwaitedProof == "" {
		return dec
	}
	s := in.Session
	if dec.Save {
		s = dec.Session
	}
	if s.IsBlocked(waitKey(in.UnwaitedProof)) {
		return dec
	}
	s.Block(waitKey(in.UnwaitedProof))
	return Decision{Block: true, Reason: ReasonWait(in.UnwaitedProof, in.Agent), Save: true, Session: s}
}

// ReasonWait fills WaitReason for agent.
func ReasonWait(proofID, agent string) string {
	how := fmt.Sprintf("Run `sigillum wait %s` now, in the foreground, and give the shell tool a timeout of at least 31 minutes when you set one.", proofID)
	if agent == "claude" {
		how = fmt.Sprintf("Run `sigillum wait %s --background` now as a background command, with a timeout of 7200000 ms.", proofID)
	}
	return fmt.Sprintf(WaitReason, proofID, how)
}

// decideProof applies the proof rules in order; the first that matches wins.
func decideProof(in Input) Decision {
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
