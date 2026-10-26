package inbox

import (
	"encoding/json"
	"errors"
	"os"
	"slices"

	"github.com/prof18/sigillum/internal/paths"
	"github.com/prof18/sigillum/internal/proof"
)

// Message is the part of a Telegram message that decides which proof it answers.
type Message struct {
	ChatID   string
	ReplyTo  string // id of the replied-to message, if any
	ThreadID string // message_thread_id, if any
}

// Match finds the proof a message answers (the same rule as the Hermes plugin):
//  1. the replied-to message is one of a proof's messages in this chat;
//  2. else the thread is a known proof thread (a proof's thread_id in this
//     chat, a [topics] value or a THREADS_FILE entry): the newest proof of
//     that project in this chat;
//  3. else no match.
//
// When rule 1 matches a proof without a thread id, the message's thread is
// remembered in THREADS_FILE for later rule-2 matches.
func Match(p paths.Paths, topics map[string]string, m Message) (proof.Record, bool, error) {
	recs, err := proof.List(p) // newest first
	if err != nil {
		return proof.Record{}, false, err
	}
	if m.ReplyTo != "" {
		for _, r := range recs {
			if r.ChatID == m.ChatID && slices.Contains(r.MessageIDs, m.ReplyTo) {
				if r.ThreadID == "" && m.ThreadID != "" {
					if err := learnThread(p, m.ThreadID, r.Project); err != nil {
						return r, true, err
					}
				}
				return r, true, nil
			}
		}
	}
	if m.ThreadID == "" {
		return proof.Record{}, false, nil
	}
	project := ""
	for _, r := range recs {
		if r.ChatID == m.ChatID && r.ThreadID == m.ThreadID {
			project = r.Project
			break
		}
	}
	if project == "" {
		for name, thread := range topics {
			if thread == m.ThreadID {
				project = name
				break
			}
		}
	}
	if project == "" {
		threads, err := readThreads(p)
		if err != nil {
			return proof.Record{}, false, err
		}
		project = threads[m.ThreadID]
	}
	if project == "" {
		return proof.Record{}, false, nil
	}
	for _, r := range recs {
		if r.Project == project && r.ChatID == m.ChatID {
			return r, true, nil
		}
	}
	return proof.Record{}, false, nil
}

func readThreads(p paths.Paths) (map[string]string, error) {
	threads := map[string]string{}
	data, err := os.ReadFile(p.Threads())
	if errors.Is(err, os.ErrNotExist) {
		return threads, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &threads); err != nil {
		return nil, err
	}
	return threads, nil
}

func learnThread(p paths.Paths, thread, project string) error {
	threads, err := readThreads(p)
	if err != nil {
		return err
	}
	if threads[thread] == project {
		return nil
	}
	threads[thread] = project
	data, err := json.MarshalIndent(threads, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.State, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(p.State, "threads-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p.Threads())
}
