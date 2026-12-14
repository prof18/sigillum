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
	got := Reason("/repo", "claude", "sess-1", "ios: sigillum capture ios")
	for _, want := range []string{"files in /repo and", "`sigillum capture`", "`sigillum review <files>`", "sigillum send <files> --platforms", "--agent claude --session sess-1", "sigillum skip \"", "sigillum skip --no-ui", "Last capture that worked here: ios: sigillum capture ios"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason lacks %q:\n%s", want, got)
		}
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
