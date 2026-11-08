// Package caption builds the text sent with every proof.
package caption

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxLen is Telegram's media caption limit, in characters.
const MaxLen = 1024

// Input is everything the caption shows.
type Input struct {
	Summary, Project, Branch, SHA string
	Dirty                         bool
	BuiltAt, Agent, SessionID     string
	ProofID                       string
	// Platforms the change affects, shown on the build line when set.
	Platforms []string
}

// Format renders the four-line caption, truncating the summary to fit MaxLen.
func Format(in Input) string {
	sha := in.SHA
	if len(sha) > 7 {
		sha = sha[:7]
	}
	if sha == "" {
		sha = "no-commit"
	}
	if in.Dirty {
		sha += "+dirty"
	}
	built := in.BuiltAt
	if built == "" {
		built = "unknown"
	}
	who := in.Agent
	if who == "" {
		who = "manual"
	}
	if sid := in.SessionID; sid != "" {
		if len(sid) > 8 {
			sid = sid[:8]
		}
		who += " " + sid
	}
	who = clip(who)
	if len(in.Platforms) > 0 {
		who += " · " + clip(strings.Join(in.Platforms, ", "))
	}
	rest := fmt.Sprintf("\n%s · %s · %s\nbuilt %s · %s\nsigillum %s",
		clip(in.Project), clip(in.Branch), sha, clip(built), who, in.ProofID)
	summary := strings.TrimSpace(in.Summary)
	if room := MaxLen - utf8.RuneCountInString(rest); utf8.RuneCountInString(summary) > room {
		runes := []rune(summary)
		summary = string(runes[:max(room-1, 0)]) + "…"
	}
	return summary + rest
}

// fieldMax bounds each metadata field so the caption always leaves room for the summary.
const fieldMax = 100

func clip(s string) string {
	if utf8.RuneCountInString(s) <= fieldMax {
		return s
	}
	return string([]rune(s)[:fieldMax-1]) + "…"
}
