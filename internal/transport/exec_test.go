package transport

import (
	"context"
	"reflect"
	"testing"

	"github.com/prof18/sigillum/internal/media"
)

type recordRunner struct{ calls [][]string }

func (r *recordRunner) Run(_ context.Context, _ []string, _, name string, args ...string) ([]byte, []byte, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	return nil, nil, nil
}

func TestExecSubstitutesPerArgument(t *testing.T) {
	r := &recordRunner{}
	e := &Exec{Command: []string{"/bin/send", "--file={file}", "{caption}", "p:{project}"}, Project: "myapp", Runner: r}
	files := []media.File{{Path: "/a.png"}, {Path: "/b.mp4"}}
	res, err := e.Send(t.Context(), "", files, "hello world")
	if err != nil || len(res.MessageIDs) != 0 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	want := [][]string{
		{"/bin/send", "--file=/a.png", "hello world", "p:myapp"},
		{"/bin/send", "--file=/b.mp4", "hello world", "p:myapp"},
	}
	if !reflect.DeepEqual(r.calls, want) {
		t.Fatalf("calls = %v", r.calls)
	}
	if id, err := e.CreateTopic(t.Context(), "x"); id != "" || err != nil {
		t.Fatalf("CreateTopic = %q, %v", id, err)
	}
}
