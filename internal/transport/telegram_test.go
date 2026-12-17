package transport

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/prof18/sigillum/internal/media"
)

const fakeToken = "000000:TEST-TOKEN"

type apiCall struct {
	Method string
	Fields map[string]string
	Files  []string
}

type fakeAPI struct {
	mu     sync.Mutex
	calls  []apiCall
	nextID int
	failOn string
}

func (f *fakeAPI) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefix := "/bot" + fakeToken + "/"
		if !strings.HasPrefix(r.URL.Path, prefix) {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		method := strings.TrimPrefix(r.URL.Path, prefix)
		call := apiCall{Method: method, Fields: map[string]string{}}
		if err := r.ParseMultipartForm(32 << 20); err == nil {
			for k, v := range r.MultipartForm.Value {
				call.Fields[k] = v[0]
			}
			for k := range r.MultipartForm.File {
				call.Files = append(call.Files, k)
			}
		} else {
			_ = r.ParseForm()
			for k, v := range r.Form {
				call.Fields[k] = v[0]
			}
		}
		f.mu.Lock()
		f.calls = append(f.calls, call)
		f.nextID++
		id := f.nextID
		fail := f.failOn == method
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case fail:
			_, _ = fmt.Fprint(w, `{"ok":false,"error_code":400,"description":"Bad Request: boom"}`)
		case method == "createForumTopic":
			_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"message_thread_id":%d,"name":"x"}}`, 4000+id)
		case method == "sendMediaGroup":
			_, _ = fmt.Fprintf(w, `{"ok":true,"result":[{"message_id":%d},{"message_id":%d}]}`, id*10, id*10+1)
		default:
			_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d}}`, id*10)
		}
	})
}

func newTelegram(t *testing.T, api *fakeAPI) *Telegram {
	t.Helper()
	srv := httptest.NewServer(api.handler(t))
	t.Cleanup(srv.Close)
	return &Telegram{BaseURL: srv.URL, Token: fakeToken, ChatID: "111111111", HTTP: srv.Client()}
}

func mediaFile(t *testing.T, name string, kind media.Kind) media.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, image.NewGray(image.Rect(0, 0, 2, 2)))
	_ = f.Close()
	return media.File{Path: path, Kind: kind}
}

func TestCreateTopic(t *testing.T) {
	api := &fakeAPI{}
	tg := newTelegram(t, api)
	id, err := tg.CreateTopic(t.Context(), "myapp")
	if err != nil || id != "4001" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if c := api.calls[0]; c.Method != "createForumTopic" || c.Fields["name"] != "myapp" || c.Fields["chat_id"] != "111111111" {
		t.Fatalf("call = %+v", c)
	}
}

func TestSinglePhotoAndVideo(t *testing.T) {
	api := &fakeAPI{}
	tg := newTelegram(t, api)
	res, err := tg.Send(t.Context(), "42", []media.File{mediaFile(t, "a.png", media.KindPhoto)}, "cap")
	if err != nil || len(res.MessageIDs) != 1 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	c := api.calls[0]
	if c.Method != "sendPhoto" || c.Fields["caption"] != "cap" || c.Fields["message_thread_id"] != "42" || len(c.Files) != 1 {
		t.Fatalf("call = %+v", c)
	}
	clip := mediaFile(t, "c.mp4", media.KindVideo)
	clip.Width, clip.Height = 1440, 3040
	if _, err := tg.Send(t.Context(), "42", []media.File{clip}, "cap"); err != nil {
		t.Fatal(err)
	}
	if c := api.calls[1]; c.Method != "sendVideo" || c.Fields["supports_streaming"] != "true" ||
		c.Fields["width"] != "1440" || c.Fields["height"] != "3040" {
		t.Fatalf("call = %+v", c)
	}
}

func TestAlbumCaptionOnFirstItem(t *testing.T) {
	api := &fakeAPI{}
	tg := newTelegram(t, api)
	clip := mediaFile(t, "c.mp4", media.KindVideo)
	clip.Width, clip.Height = 1440, 3040
	files := []media.File{mediaFile(t, "a.png", media.KindPhoto), clip}
	res, err := tg.Send(t.Context(), "42", files, "cap")
	if err != nil || len(res.MessageIDs) != 2 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	c := api.calls[0]
	var items []map[string]any
	if err := json.Unmarshal([]byte(c.Fields["media"]), &items); err != nil {
		t.Fatal(err)
	}
	if c.Method != "sendMediaGroup" || len(items) != 2 || items[0]["caption"] != "cap" || items[1]["caption"] != nil ||
		items[0]["type"] != "photo" || items[1]["type"] != "video" || items[0]["media"] != "attach://file0" ||
		items[0]["width"] != nil || items[1]["width"] != 1440.0 || items[1]["height"] != 3040.0 {
		t.Fatalf("call = %+v items = %+v", c, items)
	}
}

func TestDocumentsGoSeparately(t *testing.T) {
	api := &fakeAPI{}
	tg := newTelegram(t, api)
	res, err := tg.Send(t.Context(), "42", []media.File{mediaFile(t, "a.png", media.KindPhoto), mediaFile(t, "tall.png", media.KindDocument)}, "cap")
	if err != nil || len(res.MessageIDs) != 2 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if api.calls[0].Method != "sendPhoto" || api.calls[0].Fields["caption"] != "cap" || api.calls[1].Method != "sendDocument" || api.calls[1].Fields["caption"] != "" {
		t.Fatalf("calls = %+v", api.calls)
	}
	api.calls = nil
	if _, err := tg.Send(t.Context(), "42", []media.File{mediaFile(t, "a.png", media.KindPhoto), mediaFile(t, "b.png", media.KindPhoto), mediaFile(t, "tall.png", media.KindDocument)}, "cap"); err != nil {
		t.Fatal(err)
	}
	if api.calls[0].Method != "sendMediaGroup" || api.calls[1].Method != "sendDocument" {
		t.Fatalf("calls = %+v", api.calls)
	}
	api.calls = nil
	if _, err := tg.Send(t.Context(), "42", []media.File{mediaFile(t, "tall.png", media.KindDocument)}, "cap"); err != nil {
		t.Fatal(err)
	}
	if api.calls[0].Method != "sendDocument" || api.calls[0].Fields["caption"] != "cap" {
		t.Fatalf("calls = %+v", api.calls)
	}
}

func TestPartialFailureKeepsPostedIDs(t *testing.T) {
	api := &fakeAPI{failOn: "sendDocument"}
	tg := newTelegram(t, api)
	res, err := tg.Send(t.Context(), "42", []media.File{mediaFile(t, "a.png", media.KindPhoto), mediaFile(t, "tall.png", media.KindDocument)}, "cap")
	if err == nil || !strings.Contains(err.Error(), "Bad Request: boom") {
		t.Fatalf("err = %v", err)
	}
	if len(res.MessageIDs) != 1 {
		t.Fatalf("posted ids lost: %+v", res)
	}
	if strings.Contains(err.Error(), fakeToken) {
		t.Fatal("token leaked into the error")
	}
}

func TestTokenNeverInTransportErrors(t *testing.T) {
	tg := &Telegram{BaseURL: "http://127.0.0.1:1", Token: fakeToken, ChatID: "1", HTTP: http.DefaultClient}
	_, err := tg.CreateTopic(t.Context(), "x")
	if err == nil || strings.Contains(err.Error(), fakeToken) {
		t.Fatalf("err = %v", err)
	}
}

func TestPrivateChatTopicHint(t *testing.T) {
	api := &fakeAPI{failOn: "createForumTopic"}
	tg := newTelegram(t, api)
	_, err := tg.CreateTopic(t.Context(), "x")
	if err == nil || !strings.Contains(err.Error(), "@BotFather") {
		t.Fatalf("err = %v", err)
	}
}

func TestReact(t *testing.T) {
	api := &fakeAPI{}
	tg := newTelegram(t, api)
	if err := tg.React(t.Context(), "1940", "👀"); err != nil {
		t.Fatal(err)
	}
	c := api.calls[0]
	if c.Method != "setMessageReaction" || c.Fields["chat_id"] != "111111111" || c.Fields["message_id"] != "1940" ||
		c.Fields["reaction"] != `[{"emoji":"👀","type":"emoji"}]` {
		t.Fatalf("call = %+v", c)
	}
}
