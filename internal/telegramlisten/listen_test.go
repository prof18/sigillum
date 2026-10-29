package telegramlisten

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/paths"
	"github.com/prof18/sigillum/internal/proof"
)

const (
	fakeChat = 111111111
	fakeUser = 222222222
	token    = "000000:TEST-TOKEN"
)

var now = time.Date(2026, 10, 26, 10, 15, 0, 0, time.UTC)

// bot is a fake Bot API: queued getUpdates batches, files by file_id.
type bot struct {
	mu       sync.Mutex
	batches  []string
	offsets  []string
	files    map[string]string // file_id → file_path
	content  map[string]string // file_path → bytes
	fail     map[string]bool   // file_id → getFile fails
	conflict bool
}

func (b *bot) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case strings.HasSuffix(r.URL.Path, "/bot"+token+"/getUpdates"):
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		b.offsets = append(b.offsets, fmt.Sprint(req["offset"]))
		if b.conflict {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"ok":false,"error_code":409,"description":"Conflict: terminated by other getUpdates request"}`)
			return
		}
		batch := "[]"
		if len(b.batches) > 0 {
			batch, b.batches = b.batches[0], b.batches[1:]
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":`+batch+`}`)
	case strings.HasSuffix(r.URL.Path, "/bot"+token+"/getFile"):
		var req map[string]string
		_ = json.NewDecoder(r.Body).Decode(&req)
		path, ok := b.files[req["file_id"]]
		if !ok || b.fail[req["file_id"]] {
			_, _ = io.WriteString(w, `{"ok":false,"error_code":400,"description":"Bad Request: file not found"}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"file_id":%q,"file_path":%q}}`, req["file_id"], path)
	case strings.HasPrefix(r.URL.Path, "/file/bot"+token+"/"):
		data, ok := b.content[strings.TrimPrefix(r.URL.Path, "/file/bot"+token+"/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, data)
	default:
		http.NotFound(w, r)
	}
}

type fakeRunner struct{ calls [][]string }

func (f *fakeRunner) Run(ctx context.Context, env []string, dir, name string, args ...string) ([]byte, []byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	return execx.OS{}.Run(ctx, env, dir, name, args...)
}

type harness struct {
	l      *Listener
	b      *bot
	p      paths.Paths
	slept  []time.Duration
	stored []string
}

func newHarness(t *testing.T, cfgText string) *harness {
	t.Helper()
	p := paths.New(t.TempDir(), func(string) string { return "" })
	if cfgText == "" {
		cfgText = fmt.Sprintf("backend = \"telegram\"\nallowed_user_ids = [%d]\n[telegram]\nchat_id = \"%d\"\n", fakeUser, fakeChat)
	}
	if err := os.MkdirAll(filepath.Dir(p.Config), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Config, []byte(cfgText), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	b := &bot{files: map[string]string{}, content: map[string]string{}, fail: map[string]bool{}}
	srv := httptest.NewServer(b)
	t.Cleanup(srv.Close)
	h := &harness{b: b, p: p}
	l, err := New(cfg, Deps{
		Paths:   p,
		Runner:  &fakeRunner{},
		HTTP:    srv.Client(),
		Getenv:  func(name string) string { return map[string]string{"SIGILLUM_TELEGRAM_TOKEN": token}[name] },
		BaseURL: srv.URL,
		Now:     func() time.Time { return now },
		Sleep:   func(_ context.Context, d time.Duration) error { h.slept = append(h.slept, d); return nil },
		Stored:  func(id string) { h.stored = append(h.stored, id) },
	})
	if err != nil {
		t.Fatal(err)
	}
	h.l = l
	for _, r := range []proof.Record{
		{ID: "a-old", Project: "myapp", ChatID: fmt.Sprint(fakeChat), ThreadID: "40", MessageIDs: []string{"10"}, SentAt: now.Add(-time.Hour)},
		{ID: "a-new", Project: "myapp", ChatID: fmt.Sprint(fakeChat), ThreadID: "40", MessageIDs: []string{"20"}, SentAt: now},
	} {
		if err := proof.Save(p, r); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func (h *harness) poll(t *testing.T, batch string) {
	t.Helper()
	h.b.batches = append(h.b.batches, batch)
	if err := h.l.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) entries(t *testing.T, id string) []inbox.Entry {
	t.Helper()
	es, err := inbox.All(h.p, id)
	if err != nil {
		t.Fatal(err)
	}
	return es
}

func msg(id int, extra string) string {
	return fmt.Sprintf(`{"update_id":%d,"message":{"message_id":9%d,"message_thread_id":40,"from":{"id":%d},"chat":{"id":%d}%s}}`, id, id, fakeUser, fakeChat, extra)
}

func TestReplyWithPhoto(t *testing.T) {
	h := newHarness(t, "")
	h.b.files["big"] = "photos/file_7.jpg"
	h.b.content["photos/file_7.jpg"] = "JPEG"
	h.poll(t, `[`+msg(1, `,"reply_to_message":{"message_id":10},"caption":"too dark","photo":[{"file_id":"small","file_size":10},{"file_id":"big","file_size":2000}]`)+`]`)
	es := h.entries(t, "a-old")
	if len(es) != 1 || es[0].Text != "too dark" || len(es[0].Media) != 1 || es[0].FromUserID != fmt.Sprint(fakeUser) || es[0].MessageID != "91" {
		t.Fatalf("entries = %+v", es)
	}
	data, err := os.ReadFile(es[0].Media[0])
	if err != nil || string(data) != "JPEG" || filepath.Dir(es[0].Media[0]) != h.p.Inbox("a-old") || filepath.Ext(es[0].Media[0]) != ".jpg" {
		t.Fatalf("media %s: %q %v", es[0].Media[0], data, err)
	}
}

func TestMessageInProofThreadGoesToNewestProof(t *testing.T) {
	h := newHarness(t, "")
	h.poll(t, `[`+msg(1, `,"text":"ok"`)+`]`)
	if es := h.entries(t, "a-new"); len(es) != 1 || es[0].Text != "ok" {
		t.Fatalf("entries = %+v", es)
	}
	if len(h.stored) != 1 || h.stored[0] != "a-new" {
		t.Fatalf("stored = %v", h.stored)
	}
}

func TestReactions(t *testing.T) {
	h := newHarness(t, "")
	h.poll(t, fmt.Sprintf(`[
		{"update_id":1,"message_reaction":{"chat":{"id":%d},"message_id":20,"user":{"id":%d},"new_reaction":[{"type":"emoji","emoji":"👍"}]}},
		{"update_id":2,"message_reaction":{"chat":{"id":%d},"message_id":20,"user":{"id":333},"new_reaction":[{"type":"emoji","emoji":"👍"}]}},
		{"update_id":3,"message_reaction":{"chat":{"id":%d},"message_id":20,"actor_chat":{"id":5},"new_reaction":[{"type":"emoji","emoji":"👍"}]}}
	]`, fakeChat, fakeUser, fakeChat, fakeChat))
	es := h.entries(t, "a-new")
	if len(es) != 1 || es[0].Reaction != "👍" || es[0].FromUserID != fmt.Sprint(fakeUser) {
		t.Fatalf("entries = %+v", es)
	}
	if len(h.stored) != 1 {
		t.Fatalf("stored = %v", h.stored)
	}
}

func TestIgnoredMessages(t *testing.T) {
	h := newHarness(t, "")
	h.poll(t, fmt.Sprintf(`[
		{"update_id":1,"message":{"message_id":91,"message_thread_id":40,"from":{"id":333},"chat":{"id":%d},"text":"ok"}},
		{"update_id":2,"message":{"message_id":92,"message_thread_id":40,"from":{"id":%d},"chat":{"id":999},"text":"ok"}},
		{"update_id":3,"message":{"message_id":93,"message_thread_id":77,"from":{"id":%d},"chat":{"id":%d},"text":"ok"}}
	]`, fakeChat, fakeUser, fakeUser, fakeChat))
	if _, err := os.Stat(h.p.InboxRoot()); !os.IsNotExist(err) {
		t.Fatalf("something was stored: %v", err)
	}
}

func TestGetFileFailureDoesNotStopTheBatch(t *testing.T) {
	h := newHarness(t, "")
	h.b.files["gone"] = "videos/x.mp4"
	h.b.fail["gone"] = true
	h.poll(t, `[`+msg(1, `,"video":{"file_id":"gone","file_size":100}`)+`,`+msg(2, `,"text":"second"`)+`]`)
	es := h.entries(t, "a-new")
	if len(es) != 1 || es[0].Text != "second" {
		t.Fatalf("entries = %+v", es)
	}
	h.poll(t, `[]`)
	if got := h.b.offsets; len(got) != 2 || got[0] != "0" || got[1] != "3" {
		t.Fatalf("offsets = %v", got)
	}
	data, err := os.ReadFile(h.p.TelegramOffset())
	if err != nil || strings.TrimSpace(string(data)) != "3" {
		t.Fatalf("offset file = %q %v", data, err)
	}
}

func TestOffsetSurvivesRestart(t *testing.T) {
	h := newHarness(t, "")
	h.poll(t, `[`+msg(41, `,"text":"x"`)+`]`)
	cfg, _ := config.Load(h.p)
	l2, err := New(cfg, h.l.d)
	if err != nil {
		t.Fatal(err)
	}
	if err := l2.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := h.b.offsets; got[len(got)-1] != "42" {
		t.Fatalf("offsets = %v", got)
	}
}

func TestLargeFileIsNotDownloaded(t *testing.T) {
	h := newHarness(t, "")
	h.b.files["huge"] = "videos/huge.mp4"
	h.b.content["videos/huge.mp4"] = "x"
	h.poll(t, `[`+msg(1, `,"caption":"look","video":{"file_id":"huge","file_size":26214400}`)+`]`)
	es := h.entries(t, "a-new")
	if len(es) != 1 || len(es[0].Media) != 0 || es[0].Text != "look\n[attachment too large to download]" {
		t.Fatalf("entries = %+v", es)
	}
}

func TestVoiceRunsSTTCommand(t *testing.T) {
	script := filepath.Join(t.TempDir(), "stt.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho hello\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, fmt.Sprintf("backend = \"telegram\"\nallowed_user_ids = [%d]\nstt_command = [%q, \"{file}\"]\n[telegram]\nchat_id = \"%d\"\n", fakeUser, script, fakeChat))
	h.b.files["v"] = "voice/file_3.oga"
	h.b.content["voice/file_3.oga"] = "OGG"
	h.poll(t, `[`+msg(1, `,"voice":{"file_id":"v","file_size":3}`)+`]`)
	es := h.entries(t, "a-new")
	if len(es) != 1 || es[0].Text != "[voice] hello" || filepath.Ext(es[0].Media[0]) != ".oga" {
		t.Fatalf("entries = %+v", es)
	}
	calls := h.l.d.Runner.(*fakeRunner).calls
	if len(calls) != 1 || calls[0][0] != script || calls[0][1] != es[0].Media[0] {
		t.Fatalf("stt calls = %v", calls)
	}
}

func TestAudioMP3KeepsItsExtension(t *testing.T) {
	h := newHarness(t, "")
	h.b.files["a"] = "music/file_9.mp3"
	h.b.content["music/file_9.mp3"] = "MP3"
	h.poll(t, `[`+msg(1, `,"audio":{"file_id":"a","file_size":3}`)+`]`)
	if es := h.entries(t, "a-new"); len(es) != 1 || filepath.Ext(es[0].Media[0]) != ".mp3" {
		t.Fatalf("entries = %+v", es)
	}
}

func TestVoiceWithoutSTT(t *testing.T) {
	h := newHarness(t, "")
	h.b.files["v"] = "voice/file_3.oga"
	h.b.content["voice/file_3.oga"] = "OGG"
	h.poll(t, `[`+msg(1, `,"voice":{"file_id":"v","file_size":3}`)+`]`)
	if es := h.entries(t, "a-new"); len(es) != 1 || es[0].Text != "[voice note, not transcribed]" {
		t.Fatalf("entries = %+v", es)
	}
}

func TestTelegramFilePathCannotEscape(t *testing.T) {
	h := newHarness(t, "")
	h.b.files["d"] = "../../x"
	h.b.content["../../x"] = "DATA"
	h.poll(t, `[`+msg(1, `,"document":{"file_id":"d","file_size":4,"mime_type":"image/png","file_name":"../../evil.png"}`)+`]`)
	es := h.entries(t, "a-new")
	if len(es) != 1 || len(es[0].Media) != 1 {
		t.Fatalf("entries = %+v", es)
	}
	m := es[0].Media[0]
	if filepath.Dir(m) != h.p.Inbox("a-new") || filepath.Ext(m) != ".bin" {
		t.Fatalf("media saved at %s", m)
	}
}

func TestTokenFileModeRefused(t *testing.T) {
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte(token+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Backend: config.BackendTelegram, AllowedUserIDs: []int64{fakeUser}, Telegram: config.Telegram{TokenEnv: "SIGILLUM_TELEGRAM_TOKEN", TokenFile: file, ChatID: fmt.Sprint(fakeChat)}}
	_, err := New(cfg, Deps{Paths: paths.New(t.TempDir(), func(string) string { return "" }), Getenv: func(string) string { return "" }})
	if err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("err = %v", err)
	}
}

func TestNeedsTelegramBackend(t *testing.T) {
	cfg := config.Config{Backend: config.BackendHermes}
	if _, err := New(cfg, Deps{}); err == nil || !strings.Contains(err.Error(), "telegram") {
		t.Fatalf("err = %v", err)
	}
}

func TestConflictBacksOff(t *testing.T) {
	h := newHarness(t, "")
	h.b.conflict = true
	ctx, cancel := context.WithCancel(t.Context())
	h.l.d.Sleep = func(_ context.Context, d time.Duration) error {
		h.slept = append(h.slept, d)
		if len(h.slept) == 6 {
			cancel()
		}
		return nil
	}
	if err := h.l.Run(ctx); err != nil {
		t.Fatal(err)
	}
	want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 60 * time.Second, 60 * time.Second}
	if fmt.Sprint(h.slept) != fmt.Sprint(want) {
		t.Fatalf("slept = %v", h.slept)
	}
	log, _ := os.ReadFile(h.p.Log())
	if n := strings.Count(string(log), "telegram backend needs its own bot: another client is polling this token"); n != 6 {
		t.Fatalf("conflict logged %d times:\n%s", n, log)
	}
	if strings.Contains(string(log), token) {
		t.Fatal("token in the log")
	}
}
