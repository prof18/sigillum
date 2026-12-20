package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/gitfp"
	"github.com/prof18/sigillum/internal/lockfile"
	"github.com/prof18/sigillum/internal/logfile"
	"github.com/prof18/sigillum/internal/media"
	"github.com/prof18/sigillum/internal/project"
	"github.com/prof18/sigillum/internal/proof"
	"github.com/prof18/sigillum/internal/session"
	"github.com/prof18/sigillum/internal/transport"
)

func newSend(d Deps) *cobra.Command {
	var summary, agent, session, builtAt, dir, offscreen, external, projectName, platformList, replyTo string
	cmd := &cobra.Command{
		Use:   "send [PLATFORM=]FILE...",
		Short: "Send screenshots or recordings to the project's Telegram topic or the Plannotator Inbox, or keep them for the agent's chat",
		RunE: func(cmd *cobra.Command, args []string) error {
			if summary == "" {
				return usageError{errors.New("--summary is required")}
			}
			if len(args) == 0 {
				return usageError{errors.New("give at least one file")}
			}
			if len(args) > media.MaxFilesPerProof {
				return usageError{fmt.Errorf("at most %d files per send", media.MaxFilesPerProof)}
			}
			offscreen = strings.TrimSpace(offscreen)
			external = strings.TrimSpace(external)
			if offscreen != "" && external != "" {
				return usageError{errors.New("--offscreen and --external cannot be used together")}
			}
			platforms, err := parsePlatforms(platformList)
			if err != nil {
				return usageError{err}
			}
			parsed := parseSendFiles(args)
			files := make([]string, 0, len(parsed))
			for _, f := range parsed {
				files = append(files, f.path)
			}
			if agent != "manual" {
				if offscreen == "" && external == "" {
					if err := requireCaptures(d, files); err != nil {
						return err
					}
				}
				if err := requireCoverage(d.Paths, platforms, parsed); err != nil {
					return err
				}
				if err := requireReview(d.Paths, files); err != nil {
					return err
				}
			}
			switch {
			case offscreen != "":
				summary = "[offscreen render: " + offscreen + "] " + summary
			case external != "":
				summary = "[captured by " + external + "] " + summary
			}
			return runSend(cmd, d, sendInput{files: files, platforms: platforms, summary: summary, agent: agent, session: session, builtAt: builtAt, dir: dir, project: strings.TrimSpace(projectName), replyTo: strings.TrimSpace(replyTo)})
		},
	}
	f := cmd.Flags()
	f.StringVar(&summary, "summary", "", "what changed, one line")
	f.StringVar(&agent, "agent", "manual", "claude, codex, pi or manual")
	f.StringVar(&session, "session", "", "agent session id")
	f.StringVar(&builtAt, "built-at", "", "when the build finished (RFC3339)")
	f.StringVar(&dir, "dir", ".", "a directory inside the repository")
	f.StringVar(&offscreen, "offscreen", "", "agents only: why the real app could not be captured; the caption says it is an offscreen render")
	f.StringVar(&projectName, "project", "", "send to this project's topic instead of the repository's, so its replies reach this session")
	f.StringVar(&platformList, "platforms", "", "comma-separated platforms this change affects; agents must pass it and send a capture of each (label a file as <platform>=<file> when needed)")
	f.StringVar(&replyTo, "reply-to", "", "plannotator backend: post the proof as a reply in this Inbox thread (its id) instead of opening a new thread")
	f.StringVar(&external, "external", "", "agents only: the tool that took a real capture of the running app; the caption says it was captured by that tool")
	return cmd
}

// requireCaptures makes agents send what `sigillum capture` and `sigillum
// record` produced (the whole simulator, device, page or window), not a
// component they rendered themselves.
func requireCaptures(d Deps, files []string) error {
	dir, err := absResolved(d.Paths.Captures())
	if err != nil {
		return err
	}
	for _, f := range files {
		abs, err := absResolved(f)
		if err != nil {
			return err
		}
		if strings.HasPrefix(abs, dir+string(filepath.Separator)) || wasMade(d.Paths, abs) {
			continue
		}
		return usageError{fmt.Errorf("%s was not made by `sigillum capture` or `sigillum record`: capture the real running app with them, "+
			"pass --external \"<tool>\" for a real capture of the running app taken by another tool, "+
			"or, only if the real app cannot be captured, pass --offscreen \"<why>\"", f)}
	}
	return nil
}

type sendInput struct {
	files, platforms                               []string
	summary, agent, session, builtAt, dir, project string
	replyTo                                        string
}

func runSend(cmd *cobra.Command, d Deps, in sendInput) error {
	ctx := cmd.Context()
	cfg, err := config.Load(d.Paths)
	if err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	viaInbox := cfg.Backend == config.BackendPlannotator
	if in.replyTo != "" && !viaInbox {
		return usageError{fmt.Errorf("--reply-to needs the plannotator backend, not %q", cfg.Backend)}
	}
	info, err := project.Resolve(ctx, d.Runner, in.dir)
	if err != nil {
		return err
	}
	if in.project != "" {
		info.Name = in.project
	}
	files, err := media.Prepare(ctx, d.Runner, d.Paths.Captures(), in.files)
	if err != nil {
		return err
	}
	if cfg.Backend == config.BackendLocal || viaInbox {
		// Not filepath.Abs: cleaning link/../a.png can name another file than
		// the one Prepare checked.
		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		for i := range files {
			if !filepath.IsAbs(files[i].Path) {
				files[i].Path = wd + string(filepath.Separator) + files[i].Path
			}
		}
	}
	sender, err := d.newSender(cfg, info.Name, info.MainRoot)
	if err != nil {
		return err
	}
	thread := in.replyTo
	if cfg.Backend != config.BackendLocal && !viaInbox {
		if thread, err = resolveTopic(cmd, d, sender, info.Name); err != nil {
			return err
		}
	}

	rec := proof.Record{
		ID: proof.NewID(d.Now(), nil), Project: info.Name, RepoRoot: info.Root, Branch: info.Branch,
		SHA: info.SHA, Dirty: info.Dirty, BuiltAt: in.builtAt, Agent: in.agent, SessionID: in.session,
		Summary: in.summary, Platforms: in.platforms, Backend: cfg.Backend, ChatID: chatID(cfg), ThreadID: thread,
		Path: d.getenv("PATH"),
	}
	for _, f := range files {
		rec.Files = append(rec.Files, f.Path)
	}
	text := captionFor(rec)
	// Fingerprint before uploading, so edits made during the upload stay uncleared.
	fp, fpErr := gitfp.Compute(ctx, d.Runner, info.Root)
	if fpErr != nil {
		logfile.Event(d.Paths.Log(), d.Now(), "send-fingerprint", "project", info.Name, "error", fpErr.Error())
	}
	res, sendErr := sender.Send(ctx, thread, files, text)
	rec.MessageIDs = res.MessageIDs
	if res.ThreadID != "" {
		rec.ThreadID = res.ThreadID
	}
	rec.SentAt = d.Now()
	if sendErr != nil && len(res.MessageIDs) == 0 {
		logfile.Event(d.Paths.Log(), d.Now(), "send-failed", "project", info.Name, "error", sendErr.Error())
		return sendErr
	}
	rec.Partial = sendErr != nil
	if err := proof.Save(d.Paths, rec); err != nil {
		return err
	}
	logfile.Event(d.Paths.Log(), d.Now(), "send", "proof", rec.ID, "project", info.Name,
		"backend", cfg.Backend, "files", strconv.Itoa(len(files)), "partial", strconv.FormatBool(rec.Partial))
	if sendErr != nil {
		return fmt.Errorf("sent partially: %w", sendErr)
	}
	if fpErr == nil {
		if err := session.ClearRepo(d.Paths, info.Root, fp, rec.ID); err != nil {
			logfile.Event(d.Paths.Log(), d.Now(), "send-clear", "project", info.Name, "error", err.Error())
		}
	}
	if cfg.Backend == config.BackendLocal {
		if _, err := fmt.Fprintf(d.Stdout, "kept %s for %s\n", rec.ID, info.Name); err != nil {
			return err
		}
		return printShowInChat(d.Stdout, rec)
	}
	if _, err := fmt.Fprintf(d.Stdout, "sent %s to %s\n", rec.ID, info.Name); err != nil {
		return err
	}
	if viaInbox {
		// Plannotator hands the person's answer to this agent session.
		_, err = fmt.Fprintf(d.Stdout, "%s\nthread %s\n", replyInInbox, rec.ThreadID)
	}
	return err
}

// replyInInbox tells the agent that the reply to a plannotator proof comes
// from Plannotator, not from `sigillum wait`.
const replyInInbox = "REPLY_IN_INBOX"

// replyInInboxHint follows REPLY_IN_INBOX from `sigillum wait`, for agents
// whose skill predates the plannotator backend.
const replyInInboxHint = "The proof waits in the Plannotator Inbox: end your turn and act on its answer when it arrives."

// resolveTopic returns the project's thread id, creating the topic once. The
// lock keeps two first sends from creating two topics.
func resolveTopic(cmd *cobra.Command, d Deps, sender transport.Sender, projectName string) (string, error) {
	var thread string
	err := lockfile.With(d.Paths.TopicsLock(), func() error {
		cfg, err := config.Load(d.Paths)
		if err != nil {
			return err
		}
		if thread = cfg.Topics[projectName]; thread != "" {
			return nil
		}
		if thread, err = sender.CreateTopic(cmd.Context(), project.TopicName(projectName)); err != nil || thread == "" {
			return err
		}
		return config.SaveTopic(d.Paths, projectName, thread)
	})
	return thread, err
}

func chatID(cfg config.Config) string {
	switch cfg.Backend {
	case config.BackendHermes:
		return cfg.Hermes.ChatID
	case config.BackendTelegram:
		return cfg.Telegram.ChatID
	default:
		return ""
	}
}

// newSender builds the backend's sender; root is the main repository root,
// or "" when none is at hand.
func (d Deps) newSender(cfg config.Config, projectName, root string) (transport.Sender, error) {
	if d.NewSender != nil {
		return d.NewSender(cfg, projectName)
	}
	return transport.New(cfg, projectName, transport.Deps{Runner: d.Runner, HTTP: d.HTTP, Getenv: d.getenv, ProjectPath: root})
}

func (d Deps) getenv(key string) string {
	if d.Getenv != nil {
		return d.Getenv(key)
	}
	return os.Getenv(key)
}
