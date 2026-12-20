package transport

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/prof18/sigillum/internal/media"
)

// inboxRunner stands in for the plannotator CLI: it records each argv and
// answers like `plannotator inbox call send_message`.
type inboxRunner struct {
	calls  [][]string
	stdout string
	stderr string
	err    error
}

func (r *inboxRunner) Run(_ context.Context, _ []string, _, name string, args ...string) ([]byte, []byte, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	return []byte(r.stdout), []byte(r.stderr), r.err
}

// sentJSON decodes the JSON argument of the call at i.
func (r *inboxRunner) sentJSON(t *testing.T, i int) map[string]any {
	t.Helper()
	if len(r.calls) <= i {
		t.Fatalf("plannotator ran %d times, want call %d", len(r.calls), i+1)
	}
	call := r.calls[i]
	if want := []string{"plannotator", "inbox", "call", "send_message"}; len(call) != 5 || !reflect.DeepEqual(call[:4], want) {
		t.Fatalf("argv = %q", call)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(call[4]), &m); err != nil {
		t.Fatalf("argument is not JSON: %v", err)
	}
	return m
}

func TestPlannotatorSend(t *testing.T) {
	r := &inboxRunner{stdout: `{"message_id":"msg_1","thread_id":"thr_1","new_thread":true,"replayed":false}`}
	p := &Plannotator{Bin: "plannotator", Project: "myapp", ProjectPath: "/r", Runner: r}
	files := []media.File{{Path: "/r/a.png", Kind: media.KindPhoto}, {Path: "/r/b.mp4", Kind: media.KindVideo}}
	const proofID = "20261218T100000Z-a1b2c3"
	caption := "Settings screen shows the new toggle\nmyapp · main · abc1234\nbuilt unknown · manual\nsigillum " + proofID

	res, err := p.Send(t.Context(), "", files, caption)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.MessageIDs, []string{"msg_1"}) || res.ThreadID != "thr_1" {
		t.Fatalf("res = %+v", res)
	}
	got := r.sentJSON(t, 0)
	want := map[string]any{
		"subject":         "myapp: Settings screen shows the new toggle",
		"body":            "Settings screen shows the new toggle  \nmyapp · main · abc1234  \nbuilt unknown · manual  \nsigillum " + proofID,
		"attachments":     []any{"/r/a.png", "/r/b.mp4"},
		"approval":        "/r/a.png",
		"project_path":    "/r",
		"idempotency_key": "sigillum-" + proofID,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sent %v\nwant %v", got, want)
	}

	if _, err := p.Send(t.Context(), "", files[1:], "A caption without a proof line\nsigillum"); err != nil {
		t.Fatal(err)
	}
	got = r.sentJSON(t, 1)
	if _, ok := got["idempotency_key"]; ok {
		t.Errorf("idempotency_key sent without a proof id: %v", got)
	}
	if got["approval"] != "/r/b.mp4" {
		t.Errorf("approval = %v, want the first file when there is no photo", got["approval"])
	}
}

// A thread id makes the proof a reply in that thread, filed where the thread is.
func TestPlannotatorSendRepliesIntoThread(t *testing.T) {
	r := &inboxRunner{stdout: `{"message_id":"msg_2","thread_id":"msg_card"}`}
	p := &Plannotator{Bin: "plannotator", Project: "myapp", ProjectPath: "/r", Runner: r}
	res, err := p.Send(t.Context(), "msg_card", []media.File{{Path: "/r/a.png", Kind: media.KindPhoto}}, "New toggle\nsigillum 20261218T100000Z-a1b2c3")
	if err != nil {
		t.Fatal(err)
	}
	if res.ThreadID != "msg_card" {
		t.Fatalf("res = %+v", res)
	}
	got := r.sentJSON(t, 0)
	if got["reply_to"] != "msg_card" {
		t.Errorf("reply_to = %v, want msg_card", got["reply_to"])
	}
	if _, ok := got["project_path"]; ok {
		t.Errorf("project_path = %v, want none: the reply belongs to the thread's project", got["project_path"])
	}
}

func TestPlannotatorSubjectIsOneShortLine(t *testing.T) {
	r := &inboxRunner{stdout: `{"message_id":"msg_1","thread_id":"thr_1"}`}
	p := &Plannotator{Bin: "plannotator", Project: "myapp", ProjectPath: "/r", Runner: r}
	long := strings.Repeat("é", 150)
	if _, err := p.Send(t.Context(), "", []media.File{{Path: "/r/a.png"}}, long+"\nsigillum 20261218T100000Z-a1b2c3"); err != nil {
		t.Fatal(err)
	}
	if got, want := r.sentJSON(t, 0)["subject"], "myapp: "+strings.Repeat("é", 100); got != want {
		t.Errorf("subject = %q, want %q", got, want)
	}
}

func TestPlannotatorSendFails(t *testing.T) {
	r := &inboxRunner{stderr: "inbox_not_running: The Plannotator Inbox is off on this computer.", err: errors.New("exit status 1")}
	p := &Plannotator{Bin: "plannotator", Project: "myapp", ProjectPath: "/r", Runner: r}
	_, err := p.Send(t.Context(), "", []media.File{{Path: "/r/a.png"}}, "x\nsigillum 20261218T100000Z-a1b2c3")
	if err == nil || !strings.Contains(err.Error(), "inbox_not_running") {
		t.Fatalf("err = %v", err)
	}

	r = &inboxRunner{stdout: `{"thread_id":"thr_1"}`}
	p.Runner = r
	if _, err := p.Send(t.Context(), "", []media.File{{Path: "/r/a.png"}}, "x"); err == nil {
		t.Fatal("want an error when the result has no message_id")
	}

	r = &inboxRunner{stderr: "inbox_no_answer: the Inbox did not answer", err: errors.New("exit status 1")}
	p.Runner = r
	_, err = p.Send(t.Context(), "", []media.File{{Path: "/r/a.png"}}, "x")
	if err == nil || !strings.Contains(err.Error(), "may already be in the Inbox") {
		t.Fatalf("err = %v", err)
	}
}
