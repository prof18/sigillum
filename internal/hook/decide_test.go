package hook

import (
	"strings"
	"testing"

	"github.com/prof18/sigillum/internal/session"
)

func TestDecideRules(t *testing.T) {
	base := func() Input {
		return Input{Enabled: true, Agent: "claude", SessionID: "sess-1", Root: "/repo", FP: "fp1"}
	}
	withSession := func(in Input, s session.Session) Input {
		in.Session, in.HasSession = s, true
		return in
	}
	sess := session.Session{Agent: "claude", SessionID: "sess-1", Root: "/repo", Baseline: "fp0"}

	tests := []struct {
		name       string
		in         Input
		block      bool
		save       bool
		unanswered bool
	}{
		{name: "not enabled", in: func() Input { in := base(); in.Enabled = false; return in }()},
		{name: "no session saves the baseline", in: base(), save: true},
		{name: "unchanged since baseline", in: withSession(base(), session.Session{Baseline: "fp1"})},
		{name: "cleared by proof or skip", in: func() Input {
			in := withSession(base(), sess)
			in.Repo = session.Repo{Cleared: []string{"fp1"}}
			return in
		}()},
		{name: "already blocked once", in: withSession(base(), session.Session{Baseline: "fp0", Blocked: []string{"fp1"}}), unanswered: true},
		{name: "new change blocks", in: withSession(base(), sess), block: true, save: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Decide(tt.in)
			if d.Block != tt.block || d.Save != tt.save || d.Unanswered != tt.unanswered {
				t.Fatalf("decision = %+v", d)
			}
			if tt.block && d.Reason == "" {
				t.Fatal("block without a reason")
			}
		})
	}

	d := Decide(base())
	if d.Session.Baseline != "fp1" || d.Session.Agent != "claude" || d.Session.SessionID != "sess-1" || d.Session.Root != "/repo" {
		t.Fatalf("new session = %+v", d.Session)
	}
	d = Decide(withSession(base(), sess))
	if !d.Session.IsBlocked("fp1") {
		t.Fatalf("block not recorded: %+v", d.Session)
	}
}

func TestDecideBlocksEachChangeOnce(t *testing.T) {
	s := session.Session{Agent: "codex", SessionID: "s", Root: "/repo", Baseline: "fp0"}
	step := func(fp string) Decision {
		d := Decide(Input{Enabled: true, Agent: "codex", SessionID: "s", Root: "/repo", FP: fp, Session: s, HasSession: true})
		if d.Save {
			s = d.Session
		}
		return d
	}
	if d := step("A"); !d.Block {
		t.Fatal("A should block")
	}
	if d := step("B"); !d.Block {
		t.Fatal("B should block")
	}
	if d := step("A"); d.Block || !d.Unanswered {
		t.Fatalf("back to A: %+v", d)
	}
}

func TestBlockReasonText(t *testing.T) {
	const head = "sigillum: this task changed files in /repo and no proof was sent.\n" +
		"Decide whether the change is visible to a user of the app (screens, layout, copy, flows, behaviour you can see). Logic, data or API changes count when they change what the app shows.\n" +
		"- Visible: build and run the real app, capture it with `sigillum capture` or `sigillum record`, then run `sigillum review <files>` and look at what it prints yourself.\n" +
		"  If the capture does not show what the task asked for, or anything looks off (clipped text, wrong padding or alignment, glitches, broken images), do not send: fix it, rebuild, capture and review again. Once it is right, run:\n" +
		"  sigillum send <files> --platforms <every affected platform> --summary \"<what changed, one line>\" --agent claude --session sess-1\n" +
		"  When the change affects several platforms (for example shared code, or edits on Android, iOS and desktop), capture every one of them and send them all in that one send: one platform is not proof for the others.\n" +
		"- Not visible (refactor, tests, docs, tooling, backend-only): run\n" +
		"  sigillum skip \"<reason>\"\n" +
		"- Only if the whole repository has no user interface at all (a CLI, a library, a server with no app in the repo): run\n" +
		"  sigillum skip --no-ui \"<reason>\"\n" +
		"  and sigillum stops asking for proof here. Never use it for an app whose current change is just not visible: use plain skip.\n"
	if got := Reason("/repo", "claude", "sess-1", ""); got != head {
		t.Fatalf("reason =\n%s", got)
	}
	want := head + "Last capture that worked here: ios: sigillum capture ios"
	if got := Reason("/repo", "claude", "sess-1", "ios: sigillum capture ios"); got != want {
		t.Fatalf("reason =\n%s", got)
	}
}

func TestDecideAsksOnceForTheSkippedWait(t *testing.T) {
	s := session.Session{Agent: "claude", SessionID: "s", Root: "/repo", Baseline: "fp0"}
	in := Input{
		Enabled: true, Agent: "claude", SessionID: "s", Root: "/repo", FP: "fp1", Session: s, HasSession: true,
		Repo: session.Repo{Cleared: []string{"fp1"}}, UnwaitedProof: "p1",
	}
	d := Decide(in)
	if !d.Block || !d.Save || !strings.Contains(d.Reason, "sigillum wait p1 --background") {
		t.Fatalf("decision = %+v", d)
	}
	in.Session = d.Session
	if d := Decide(in); d.Block {
		t.Fatalf("asked twice: %+v", d)
	}

	// An unproven change is asked for first.
	in = Input{Enabled: true, Agent: "codex", SessionID: "s", Root: "/repo", FP: "fp2", Session: s, HasSession: true, UnwaitedProof: "p1"}
	if d := Decide(in); !d.Block || strings.Contains(d.Reason, "sigillum wait") {
		t.Fatalf("decision = %+v", d)
	}
	// With no session yet, the baseline is saved together with the wait block.
	in = Input{Enabled: true, Agent: "codex", SessionID: "s", Root: "/repo", FP: "fp2", UnwaitedProof: "p1"}
	d = Decide(in)
	if !d.Block || d.Session.Baseline != "fp2" || !d.Session.IsBlocked("wait:p1") || !strings.Contains(d.Reason, "in the foreground") {
		t.Fatalf("decision = %+v", d)
	}
}
