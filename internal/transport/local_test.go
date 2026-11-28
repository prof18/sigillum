package transport

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/media"
)

func TestLocalOpensFilesWhenAsked(t *testing.T) {
	r := &recordRunner{}
	l := &Local{Open: true, Runner: r}
	res, err := l.Send(t.Context(), "", []media.File{{Path: "/a.png"}, {Path: "/b.mp4"}}, "caption")
	if err != nil || len(res.MessageIDs) != 0 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	want := [][]string{{"/usr/bin/open", "/a.png"}, {"/usr/bin/open", "/b.mp4"}}
	if !reflect.DeepEqual(r.calls, want) {
		t.Fatalf("calls = %v", r.calls)
	}
}

func TestLocalDoesNotOpenByDefault(t *testing.T) {
	r := &recordRunner{}
	l := &Local{Runner: r}
	if _, err := l.Send(t.Context(), "", []media.File{{Path: "/a.png"}}, "caption"); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("calls = %v", r.calls)
	}
	if id, err := l.CreateTopic(t.Context(), "x"); id != "" || err != nil {
		t.Fatalf("CreateTopic = %q, %v", id, err)
	}
}

type failRunner struct{ calls [][]string }

func (r *failRunner) Run(_ context.Context, _ []string, _, name string, args ...string) ([]byte, []byte, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	return nil, nil, errors.New("open failed")
}

func TestLocalKeepsGoingWhenOpenFails(t *testing.T) {
	r := &failRunner{}
	l := &Local{Open: true, Runner: r}
	res, err := l.Send(t.Context(), "", []media.File{{Path: "/a.png"}, {Path: "/b.mp4"}}, "caption")
	if err != nil || len(res.MessageIDs) != 0 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	want := [][]string{{"/usr/bin/open", "/a.png"}, {"/usr/bin/open", "/b.mp4"}}
	if !reflect.DeepEqual(r.calls, want) {
		t.Fatalf("calls = %v", r.calls)
	}
}

func TestNewLocal(t *testing.T) {
	r := &recordRunner{}
	s, err := New(config.Config{Backend: config.BackendLocal, Local: config.Local{Open: true}}, "myapp", Deps{Runner: r})
	if err != nil {
		t.Fatal(err)
	}
	l, ok := s.(*Local)
	if !ok || !l.Open {
		t.Fatalf("New = %#v", s)
	}
}
