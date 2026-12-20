package transport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/media"
)

// maxSubjectRunes caps the caption line used in an Inbox thread's subject.
const maxSubjectRunes = 100

// Plannotator posts each proof as one new Plannotator Inbox thread, or as a
// reply in the thread Send is given. The person answers in the Inbox, and
// Plannotator hands the answer to the agent session that sent the proof;
// sigillum never reads it.
type Plannotator struct {
	Bin, Project, ProjectPath string
	Runner                    execx.Runner
}

type sendMessage struct {
	Subject        string   `json:"subject"`
	Body           string   `json:"body"`
	Attachments    []string `json:"attachments,omitempty"`
	Approval       string   `json:"approval,omitempty"`
	ProjectPath    string   `json:"project_path,omitempty"`
	ReplyTo        string   `json:"reply_to,omitempty"`
	IdempotencyKey string   `json:"idempotency_key,omitempty"`
}

type sendResult struct {
	MessageID string `json:"message_id"`
	ThreadID  string `json:"thread_id"`
}

// CreateTopic implements Sender; the Inbox has no topics.
func (*Plannotator) CreateTopic(context.Context, string) (string, error) { return "", nil }

// Send implements Sender with one `inbox call send_message` whose JSON goes
// as a single argument, never through a shell. A non-empty threadID makes the
// proof a reply in that thread, which keeps its own project.
func (p *Plannotator) Send(ctx context.Context, threadID string, files []media.File, caption string) (Result, error) {
	lines := strings.Split(caption, "\n")
	msg := sendMessage{
		Subject:     p.Project + ": " + firstRunes(lines[0], maxSubjectRunes),
		Body:        strings.Join(lines, "  \n"), // Markdown hard breaks keep one line per caption line
		ProjectPath: p.ProjectPath,
	}
	if threadID != "" {
		msg.ReplyTo, msg.ProjectPath = threadID, ""
	}
	for _, f := range files {
		msg.Attachments = append(msg.Attachments, f.Path)
		if msg.Approval == "" && f.Kind == media.KindPhoto {
			msg.Approval = f.Path
		}
	}
	if msg.Approval == "" && len(files) > 0 {
		msg.Approval = files[0].Path
	}
	if id, ok := strings.CutPrefix(lines[len(lines)-1], "sigillum "); ok && id != "" && !strings.ContainsAny(id, " \t") {
		msg.IdempotencyKey = "sigillum-" + id
	}
	arg, err := json.Marshal(msg)
	if err != nil {
		return Result{}, err
	}
	out, stderr, err := p.Runner.Run(ctx, nil, "", p.Bin, "inbox", "call", "send_message", string(arg))
	if err != nil {
		text := strings.TrimSpace(string(stderr))
		if strings.HasPrefix(text, "inbox_no_answer") {
			return Result{}, fmt.Errorf("%s send_message: %w: %s (the message may already be in the Inbox)", p.Bin, err, text)
		}
		return Result{}, fmt.Errorf("%s send_message: %w: %s", p.Bin, err, text)
	}
	var res sendResult
	if err := json.Unmarshal(out, &res); err != nil {
		return Result{}, fmt.Errorf("%s send_message: unreadable result: %w", p.Bin, err)
	}
	if res.MessageID == "" {
		return Result{}, errors.New(p.Bin + " send_message: the result has no message_id")
	}
	return Result{MessageIDs: []string{res.MessageID}, ThreadID: res.ThreadID}, nil
}

// firstRunes returns s cut to n runes, trimmed.
func firstRunes(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
