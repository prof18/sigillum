package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/prof18/sigillum/internal/media"
)

// Telegram sends through the Bot API. Errors never include the token.
type Telegram struct {
	BaseURL, Token, ChatID string
	HTTP                   *http.Client
}

type apiResponse struct {
	OK          bool            `json:"ok"`
	Description string          `json:"description"`
	Result      json.RawMessage `json:"result"`
}

// CreateTopic implements Sender.
func (t *Telegram) CreateTopic(ctx context.Context, name string) (string, error) {
	body := url.Values{"chat_id": {t.ChatID}, "name": {name}}
	raw, err := t.call(ctx, "createForumTopic", "application/x-www-form-urlencoded", strings.NewReader(body.Encode()))
	if err != nil {
		return "", fmt.Errorf("%w (enable topics for your bot in @BotFather, or use a group with topics)", err)
	}
	var topic struct {
		ID int64 `json:"message_thread_id"`
	}
	if err := json.Unmarshal(raw, &topic); err != nil || topic.ID == 0 {
		return "", errors.New("telegram createForumTopic: unexpected response")
	}
	return strconv.FormatInt(topic.ID, 10), nil
}

// React implements Reactor: emoji becomes the bot's reaction to messageID.
func (t *Telegram) React(ctx context.Context, messageID, emoji string) error {
	reaction, err := json.Marshal([]map[string]string{{"type": "emoji", "emoji": emoji}})
	if err != nil {
		return err
	}
	body := url.Values{"chat_id": {t.ChatID}, "message_id": {messageID}, "reaction": {string(reaction)}}
	_, err = t.call(ctx, "setMessageReaction", "application/x-www-form-urlencoded", strings.NewReader(body.Encode()))
	return err
}

// Send implements Sender. Photos and videos go first (an album when there are
// two or more, which carries the caption); images outside the photo limits
// follow as documents, because an album cannot mix them in.
func (t *Telegram) Send(ctx context.Context, threadID string, files []media.File, caption string) (Result, error) {
	var visual, docs []media.File
	for _, f := range files {
		if f.Kind == media.KindDocument {
			docs = append(docs, f)
		} else {
			visual = append(visual, f)
		}
	}
	var res Result
	switch len(visual) {
	case 0:
	case 1:
		id, err := t.sendOne(ctx, threadID, visual[0], caption)
		if err != nil {
			return res, err
		}
		res.MessageIDs = append(res.MessageIDs, id)
		caption = ""
	default:
		ids, err := t.sendAlbum(ctx, threadID, visual, caption)
		if err != nil {
			return res, err
		}
		res.MessageIDs = append(res.MessageIDs, ids...)
		caption = ""
	}
	for _, d := range docs {
		id, err := t.sendOne(ctx, threadID, d, caption)
		if err != nil {
			return res, err
		}
		res.MessageIDs = append(res.MessageIDs, id)
		caption = ""
	}
	return res, nil
}

func (t *Telegram) sendOne(ctx context.Context, threadID string, f media.File, caption string) (string, error) {
	method, field := "sendPhoto", "photo"
	fields := map[string]string{}
	switch f.Kind {
	case media.KindVideo:
		method, field = "sendVideo", "video"
		fields["supports_streaming"] = "true"
		// Telegram shows a large video as a square when the size is missing.
		fields["width"] = strconv.Itoa(f.Width)
		fields["height"] = strconv.Itoa(f.Height)
	case media.KindDocument:
		method, field = "sendDocument", "document"
	case media.KindPhoto:
	}
	if caption != "" {
		fields["caption"] = caption
	}
	raw, err := t.multipart(ctx, method, threadID, fields, map[string]string{field: f.Path})
	if err != nil {
		return "", err
	}
	var msg struct {
		ID int64 `json:"message_id"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return "", fmt.Errorf("telegram %s: unexpected response", method)
	}
	return strconv.FormatInt(msg.ID, 10), nil
}

func (t *Telegram) sendAlbum(ctx context.Context, threadID string, files []media.File, caption string) ([]string, error) {
	type item struct {
		Type    string `json:"type"`
		Media   string `json:"media"`
		Caption string `json:"caption,omitempty"`
		Width   int    `json:"width,omitempty"`
		Height  int    `json:"height,omitempty"`
	}
	items := make([]item, len(files))
	attach := map[string]string{}
	for i, f := range files {
		name := "file" + strconv.Itoa(i)
		kind := "photo"
		if f.Kind == media.KindVideo {
			kind = "video"
		}
		items[i] = item{Type: kind, Media: "attach://" + name, Width: f.Width, Height: f.Height}
		attach[name] = f.Path
	}
	items[0].Caption = caption
	mediaJSON, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	raw, err := t.multipart(ctx, "sendMediaGroup", threadID, map[string]string{"media": string(mediaJSON)}, attach)
	if err != nil {
		return nil, err
	}
	var msgs []struct {
		ID int64 `json:"message_id"`
	}
	if err := json.Unmarshal(raw, &msgs); err != nil {
		return nil, errors.New("telegram sendMediaGroup: unexpected response")
	}
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		ids[i] = strconv.FormatInt(m.ID, 10)
	}
	return ids, nil
}

func (t *Telegram) multipart(ctx context.Context, method, threadID string, fields, files map[string]string) (json.RawMessage, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fields["chat_id"] = t.ChatID
	if threadID != "" {
		fields["message_thread_id"] = threadID
	}
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			return nil, err
		}
	}
	for field, path := range files {
		if err := attachFile(w, field, path); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return t.call(ctx, method, w.FormDataContentType(), &buf)
}

func attachFile(w *multipart.Writer, field, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	part, err := w.CreateFormFile(field, filepath.Base(path))
	if err != nil {
		return err
	}
	_, err = io.Copy(part, f)
	return err
}

func (t *Telegram) call(ctx context.Context, method, contentType string, body io.Reader) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.BaseURL+"/bot"+t.Token+"/"+method, body)
	if err != nil {
		return nil, fmt.Errorf("telegram %s: bad request", method)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := t.HTTP.Do(req)
	if err != nil {
		// *url.Error embeds the URL, which contains the token: keep only the cause.
		var uerr *url.Error
		if errors.As(err, &uerr) {
			err = uerr.Err
		}
		return nil, fmt.Errorf("telegram %s: %w", method, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var r apiResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return nil, fmt.Errorf("telegram %s: HTTP %d", method, resp.StatusCode)
	}
	if !r.OK {
		return nil, fmt.Errorf("telegram %s: %s", method, r.Description)
	}
	return r.Result, nil
}
