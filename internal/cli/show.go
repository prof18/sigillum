package cli

import (
	"fmt"
	"io"

	"github.com/prof18/sigillum/internal/caption"
	"github.com/prof18/sigillum/internal/proof"
)

// ShowInChat starts the block that tells an agent on the local backend to
// recap the proof in its chat and ask the user to approve it.
const ShowInChat = "SHOW_IN_CHAT"

// showInChatHint ends the block, so an agent whose skill predates the local
// backend still knows what to do with it.
const showInChatHint = "Recap this proof in your chat reply with every file path in full, " +
	"ask the user to approve it or say what to change, and end your turn: " +
	"their next message is the answer."

// captionFor is the four-line caption of rec.
func captionFor(rec proof.Record) string {
	return caption.Format(caption.Input{
		Summary: rec.Summary, Project: rec.Project, Branch: rec.Branch, SHA: rec.SHA,
		Dirty: rec.Dirty, BuiltAt: rec.BuiltAt, Agent: rec.Agent, SessionID: rec.SessionID,
		ProofID: rec.ID, Platforms: rec.Platforms,
	})
}

// printShowInChat prints ShowInChat, the caption, one "file: " line per file
// and showInChatHint.
func printShowInChat(w io.Writer, rec proof.Record) error {
	if _, err := fmt.Fprintf(w, "%s\n%s\n", ShowInChat, captionFor(rec)); err != nil {
		return err
	}
	for _, f := range rec.Files {
		if _, err := fmt.Fprintf(w, "file: %s\n", f); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(w, showInChatHint)
	return err
}
