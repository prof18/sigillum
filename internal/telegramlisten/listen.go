// Package telegramlisten polls the Bot API for the telegram backend and stores
// replies to proofs in the inbox. The hermes backend gets replies through the
// Hermes plugin instead, because only one client may poll a bot token.
package telegramlisten

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/inbox"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/paths"
	"github.com/prof18/sigillum/internal/transport"
)

// Limits and texts shared with the Hermes plugin.
const (
	// MaxDownload is the Bot API getFile limit for bots.
	MaxDownload    = 20 << 20
	tooLarge       = "[attachment too large to download]"
	notTranscribed = "[voice note, not transcribed]"
	pollTimeout    = 50
	backoffStart   = 5 * time.Second
	backoffMax     = 60 * time.Second
	conflictText   = "telegram backend needs its own bot: another client is polling this token"
)

var mediaExts = []string{".jpg", ".jpeg", ".png", ".webp", ".mp4", ".ogg", ".oga", ".m4a", ".mp3"}

// Deps are the outside resources the listener uses.
type Deps struct {
	Paths   paths.Paths
	Runner  execx.Runner
	HTTP    *http.Client
	Getenv  func(string) string
	BaseURL string
	Now     func() time.Time
	// Sleep waits between retries; nil means a real timer.
	Sleep func(context.Context, time.Duration) error
	// Stored is called with the proof id after each reply is stored; nil skips it.
	Stored func(proofID string)
}

// Listener polls getUpdates and writes inbox entries.
type Listener struct {
	cfg   config.Config
	token string
	d     Deps
}

// New checks that cfg uses the telegram backend and resolves its token.
func New(cfg config.Config, d Deps) (*Listener, error) {
	if cfg.Backend != config.BackendTelegram {
		return nil, fmt.Errorf("sigillum listen works only with backend = \"telegram\" (the hermes backend gets replies through the Hermes plugin), got %q", cfg.Backend)
	}
	token, err := transport.TelegramToken(cfg, d.Runner, d.Getenv)
	if err != nil {
		return nil, err
	}
	if d.BaseURL == "" {
		d.BaseURL = transport.DefaultBaseURL
	}
	if d.HTTP == nil {
		d.HTTP = &http.Client{Timeout: 2 * time.Minute}
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Sleep == nil {
		d.Sleep = sleep
	}
	return &Listener{cfg: cfg, token: token, d: d}, nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Run polls until ctx is done, backing off 5 s doubling to 60 s after errors.
func (l *Listener) Run(ctx context.Context) error {
	backoff := backoffStart
	for ctx.Err() == nil {
		err := l.Poll(ctx)
		if err == nil {
			backoff = backoffStart
			continue
		}
		if ctx.Err() != nil {
			continue // stopping, not a poll failure
		}
		if errors.Is(err, errConflict) {
			l.log("listen_conflict", "error", conflictText)
		} else {
			l.log("listen_error", "error", err.Error())
		}
		// A cancelled sleep ends the loop through ctx.Err().
		_ = l.d.Sleep(ctx, backoff)
		backoff = min(backoff*2, backoffMax)
	}
	return nil
}

var errConflict = errors.New(conflictText)

type apiResponse struct {
	OK          bool            `json:"ok"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Result      json.RawMessage `json:"result"`
}

type user struct {
	ID int64 `json:"id"`
}

type chat struct {
	ID int64 `json:"id"`
}

type file struct {
	FileID   string `json:"file_id"`
	FileSize int64  `json:"file_size"`
	MimeType string `json:"mime_type"`
}

type message struct {
	MessageID       int64  `json:"message_id"`
	MessageThreadID int64  `json:"message_thread_id"`
	From            *user  `json:"from"`
	Chat            chat   `json:"chat"`
	Text            string `json:"text"`
	Caption         string `json:"caption"`
	ReplyTo         *struct {
		MessageID int64 `json:"message_id"`
	} `json:"reply_to_message"`
	Photo    []file `json:"photo"`
	Video    *file  `json:"video"`
	Voice    *file  `json:"voice"`
	Audio    *file  `json:"audio"`
	Document *file  `json:"document"`
}

type reaction struct {
	Chat        chat  `json:"chat"`
	MessageID   int64 `json:"message_id"`
	User        *user `json:"user"`
	NewReaction []struct {
		Type  string `json:"type"`
		Emoji string `json:"emoji"`
	} `json:"new_reaction"`
}

type update struct {
	UpdateID        int64     `json:"update_id"`
	Message         *message  `json:"message"`
	MessageReaction *reaction `json:"message_reaction"`
}

// Poll fetches one batch, handles each update on its own, and saves the next
// offset whatever happened to the updates.
func (l *Listener) Poll(ctx context.Context) error {
	offset := l.readOffset()
	body, _ := json.Marshal(map[string]any{
		"offset":          offset,
		"timeout":         pollTimeout,
		"allowed_updates": []string{"message", "message_reaction"},
	})
	raw, err := l.call(ctx, "getUpdates", body)
	if err != nil {
		return err
	}
	var updates []update
	if err := json.Unmarshal(raw, &updates); err != nil {
		return fmt.Errorf("telegram getUpdates: %w", err)
	}
	next := offset
	for _, u := range updates {
		if err := l.handle(ctx, u); err != nil {
			l.log("listen_update_error", "update", strconv.FormatInt(u.UpdateID, 10), "error", err.Error())
		}
		next = max(next, u.UpdateID+1)
	}
	if next != offset {
		return l.writeOffset(next)
	}
	return nil
}

func (l *Listener) handle(ctx context.Context, u update) error {
	switch {
	case u.Message != nil:
		return l.handleMessage(ctx, u.Message)
	case u.MessageReaction != nil:
		return l.handleReaction(u.MessageReaction)
	}
	return nil
}

func (l *Listener) allowed(u *user) bool {
	return u != nil && slices.Contains(l.cfg.AllowedUserIDs, u.ID)
}

func (l *Listener) handleMessage(ctx context.Context, m *message) error {
	chatID := strconv.FormatInt(m.Chat.ID, 10)
	if chatID != l.cfg.Telegram.ChatID || !l.allowed(m.From) {
		return nil
	}
	msg := inbox.Message{ChatID: chatID}
	if m.ReplyTo != nil {
		msg.ReplyTo = strconv.FormatInt(m.ReplyTo.MessageID, 10)
	}
	if m.MessageThreadID != 0 {
		msg.ThreadID = strconv.FormatInt(m.MessageThreadID, 10)
	}
	rec, ok, err := inbox.Match(l.d.Paths, l.cfg.Topics, msg)
	if err != nil || !ok {
		return err
	}
	now := l.d.Now()
	e := inbox.Entry{
		ProofID:    rec.ID,
		FromUserID: strconv.FormatInt(m.From.ID, 10),
		MessageID:  strconv.FormatInt(m.MessageID, 10),
		ReceivedAt: now,
	}
	var texts []string
	if t := m.Text + m.Caption; strings.TrimSpace(t) != "" {
		texts = append(texts, t)
	}
	att, audio := attachment(m)
	if att != nil {
		if att.FileSize > MaxDownload {
			texts = append(texts, tooLarge)
		} else {
			dest, err := l.download(ctx, att.FileID, l.d.Paths.Inbox(rec.ID), now)
			if err != nil {
				return err
			}
			e.Media = []string{dest}
			if audio {
				texts = append(texts, l.transcribe(ctx, dest))
			}
		}
	}
	e.Text = strings.Join(texts, "\n")
	return l.write(e)
}

// write stores e and tells Stored.
func (l *Listener) write(e inbox.Entry) error {
	if err := inbox.Write(l.d.Paths, e); err != nil {
		return err
	}
	if l.d.Stored != nil {
		l.d.Stored(e.ProofID)
	}
	return nil
}

// attachment picks the one file of a message worth keeping, and whether it is audio.
func attachment(m *message) (*file, bool) {
	switch {
	case len(m.Photo) > 0:
		// Sizes come smallest first.
		return &m.Photo[len(m.Photo)-1], false
	case m.Video != nil:
		return m.Video, false
	case m.Voice != nil:
		return m.Voice, true
	case m.Audio != nil:
		return m.Audio, true
	case m.Document != nil && strings.HasPrefix(m.Document.MimeType, "image/"):
		return m.Document, false
	}
	return nil, false
}

func (l *Listener) handleReaction(r *reaction) error {
	chatID := strconv.FormatInt(r.Chat.ID, 10)
	// Anonymous reactions (no user) cannot be checked against allowed_user_ids.
	if chatID != l.cfg.Telegram.ChatID || !l.allowed(r.User) {
		return nil
	}
	emoji := ""
	for _, nr := range r.NewReaction {
		if nr.Type == "emoji" && nr.Emoji != "" {
			emoji = nr.Emoji
			break
		}
	}
	if emoji == "" {
		return nil
	}
	messageID := strconv.FormatInt(r.MessageID, 10)
	rec, ok, err := inbox.Match(l.d.Paths, nil, inbox.Message{ChatID: chatID, ReplyTo: messageID})
	if err != nil || !ok {
		return err
	}
	return l.write(inbox.Entry{
		ProofID:    rec.ID,
		Reaction:   emoji,
		FromUserID: strconv.FormatInt(r.User.ID, 10),
		MessageID:  messageID,
		ReceivedAt: l.d.Now(),
	})
}

// download saves a file under a generated name in dir; Telegram's file path
// only picks the extension, from an allowlist.
func (l *Listener) download(ctx context.Context, fileID, dir string, now time.Time) (string, error) {
	body, _ := json.Marshal(map[string]string{"file_id": fileID})
	raw, err := l.call(ctx, "getFile", body)
	if err != nil {
		return "", err
	}
	var f struct {
		FilePath string `json:"file_path"`
	}
	if err := json.Unmarshal(raw, &f); err != nil || f.FilePath == "" {
		return "", errors.New("telegram getFile: no file_path")
	}
	ext := strings.ToLower(filepath.Ext(f.FilePath))
	if !slices.Contains(mediaExts, ext) {
		ext = ".bin"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.d.BaseURL+"/file/bot"+l.token+"/"+f.FilePath, nil)
	if err != nil {
		return "", errors.New("telegram file download: bad request")
	}
	resp, err := l.d.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("telegram file download: %w", stripURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("telegram file download: HTTP %d", resp.StatusCode)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, strconv.FormatInt(now.UnixNano(), 10)+"-0"+ext)
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	_, err = io.Copy(out, io.LimitReader(resp.Body, MaxDownload+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dest)
		return "", fmt.Errorf("telegram file download: %w", stripURL(err))
	}
	return dest, nil
}

// transcribe runs stt_command with {file} replaced; its stdout is the transcript.
func (l *Listener) transcribe(ctx context.Context, path string) string {
	if len(l.cfg.STTCommand) == 0 || l.d.Runner == nil {
		return notTranscribed
	}
	argv := make([]string, len(l.cfg.STTCommand))
	for i, a := range l.cfg.STTCommand {
		argv[i] = strings.ReplaceAll(a, "{file}", path)
	}
	out, _, err := l.d.Runner.Run(ctx, nil, "", argv[0], argv[1:]...)
	text := strings.TrimSpace(string(out))
	if err != nil || text == "" {
		if err != nil {
			l.log("listen_stt_error", "error", err.Error())
		}
		return notTranscribed
	}
	return "[voice] " + text
}

func (l *Listener) call(ctx context.Context, method string, body []byte) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.d.BaseURL+"/bot"+l.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("telegram %s: bad request", method)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := l.d.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("telegram %s: %w", method, stripURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	var r apiResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&r); err != nil {
		return nil, fmt.Errorf("telegram %s: HTTP %d", method, resp.StatusCode)
	}
	if !r.OK {
		if resp.StatusCode == http.StatusConflict || r.ErrorCode == http.StatusConflict {
			return nil, errConflict
		}
		return nil, fmt.Errorf("telegram %s: %s", method, r.Description)
	}
	return r.Result, nil
}

// stripURL drops the request URL, which contains the token, from an error.
func stripURL(err error) error {
	var uerr *url.Error
	if errors.As(err, &uerr) {
		return uerr.Err
	}
	return err
}

func (l *Listener) readOffset() int64 {
	data, err := os.ReadFile(l.d.Paths.TelegramOffset())
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	return n
}

func (l *Listener) writeOffset(n int64) error {
	path := l.d.Paths.TelegramOffset()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.FormatInt(n, 10)+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (l *Listener) log(name string, kv ...string) {
	logfile.Event(l.d.Paths.Log(), l.d.Now(), name, kv...)
}
