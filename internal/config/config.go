// Package config loads sigillum's TOML configuration.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/prof18/sigillum/internal/paths"
)

// Backends sigillum can send through.
const (
	BackendLocal    = "local"
	BackendHermes   = "hermes"
	BackendTelegram = "telegram"
	BackendExec     = "exec"
	// BackendPlannotator posts proof to the Plannotator Inbox, which hands
	// the person's answer to the agent session that sent it.
	BackendPlannotator = "plannotator"
)

// DefaultWait is how long `sigillum wait` waits when wait_timeout is unset.
const DefaultWait = 30 * time.Minute

// MaxBackgroundWait is the longest `sigillum wait --background` may wait:
// Claude Code stops a background command after two hours, and the wait must
// answer before that.
const MaxBackgroundWait = 115 * time.Minute

// Placeholders in the [wake] commands.
const (
	WakeSession = "{session}"
	WakePrompt  = "{prompt}"
)

// DefaultWakeCommands resume an agent session with a prompt. `claude --bg`
// continues the session in the background under the same id, or starts a copy
// when the session is still open somewhere else.
var DefaultWakeCommands = map[string][]string{
	"claude": {"claude", "--bg", "--resume", WakeSession, WakePrompt},
	"codex":  {"codex", "exec", "resume", WakeSession, WakePrompt},
	"pi":     {"pi", "-p", "--session", WakeSession, WakePrompt},
}

// DefaultApprovalWords are compared after trimming and lowercasing.
var DefaultApprovalWords = []string{"placet", "ok", "👍", "✅", "lgtm", "va bene", "perfetto"}

// Config mirrors config.toml.
type Config struct {
	Backend          string            `toml:"backend"`
	AllowedUserIDs   []int64           `toml:"allowed_user_ids"`
	ApprovalWordList []string          `toml:"approval_words"`
	WaitTimeoutText  string            `toml:"wait_timeout"`
	BackgroundWait   string            `toml:"background_wait_timeout"`
	Wake             Wake              `toml:"wake"`
	DisabledProjects []string          `toml:"disabled_projects"`
	HelperApp        string            `toml:"helper_app"`
	STTCommand       []string          `toml:"stt_command"`
	Hermes           Hermes            `toml:"hermes"`
	Telegram         Telegram          `toml:"telegram"`
	Exec             Exec              `toml:"exec"`
	Local            Local             `toml:"local"`
	Plannotator      Plannotator       `toml:"plannotator"`
	Topics           map[string]string `toml:"topics"`

	// Exists reports whether the config file was found.
	Exists bool `toml:"-"`
}

// Hermes configures the hermes backend: proof is sent through the Bot API with
// the Hermes bot's token, and replies come back through the Hermes plugin.
type Hermes struct {
	Bin           string `toml:"bin"`
	ChatID        string `toml:"chat_id"`
	TokenKeychain string `toml:"token_keychain"`
	TokenFile     string `toml:"token_file"`
}

// Telegram configures the telegram backend.
type Telegram struct {
	TokenEnv      string `toml:"token_env"`
	TokenKeychain string `toml:"token_keychain"`
	TokenFile     string `toml:"token_file"`
	ChatID        string `toml:"chat_id"`
}

// Wake configures `sigillum wake`: resuming the agent that sent a proof when
// the user replies after it stopped waiting.
type Wake struct {
	// Disabled leaves late replies in the inbox for the next session.
	Disabled bool     `toml:"disabled"`
	Claude   []string `toml:"claude"`
	Codex    []string `toml:"codex"`
	Pi       []string `toml:"pi"`
}

// Command returns the resume command for agent, or nil when there is none.
func (w Wake) Command(agent string) []string {
	var cmd []string
	switch agent {
	case "claude":
		cmd = w.Claude
	case "codex":
		cmd = w.Codex
	case "pi":
		cmd = w.Pi
	}
	if len(cmd) == 0 {
		cmd = DefaultWakeCommands[agent]
	}
	return cmd
}

// Exec configures the exec backend.
type Exec struct {
	Command []string `toml:"command"`
}

// Local configures the local backend: proof stays on this Mac and the agent
// shows it in its chat.
type Local struct {
	// Open opens each proof file with /usr/bin/open when it is sent.
	Open bool `toml:"open"`
}

// Plannotator configures the plannotator backend.
type Plannotator struct {
	Bin string `toml:"bin"`
}

// Load reads the config file, or returns defaults when it does not exist. It
// never validates: only commands that talk to a backend call Validate.
func Load(p paths.Paths) (Config, error) {
	cfg := Config{}
	data, err := os.ReadFile(p.Config)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return cfg, fmt.Errorf("read config %s: %w", p.Config, err)
	default:
		if err := toml.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("parse config %s: %w", p.Config, err)
		}
		cfg.Exists = true
	}
	if cfg.Backend == "" {
		cfg.Backend = BackendLocal
	}
	if cfg.Hermes.Bin == "" {
		cfg.Hermes.Bin = "hermes"
	}
	if cfg.Plannotator.Bin == "" {
		cfg.Plannotator.Bin = "plannotator"
	}
	if cfg.Telegram.TokenEnv == "" {
		cfg.Telegram.TokenEnv = "SIGILLUM_TELEGRAM_TOKEN"
	}
	if cfg.Topics == nil {
		cfg.Topics = map[string]string{}
	}
	return cfg, nil
}

// Validate checks the settings the selected backend needs.
func (c Config) Validate() error {
	switch c.Backend {
	case BackendLocal:
	case BackendHermes:
		if c.Hermes.ChatID == "" {
			return errors.New("config: hermes.chat_id is required for backend \"hermes\"")
		}
		if c.Hermes.TokenKeychain == "" && !filepath.IsAbs(c.Hermes.TokenFile) {
			return errors.New("config: set hermes.token_keychain (a Keychain item) or hermes.token_file (an absolute path) for the Hermes bot token")
		}
	case BackendTelegram:
		if c.Telegram.ChatID == "" {
			return errors.New("config: telegram.chat_id is required for backend \"telegram\"")
		}
		if c.Telegram.TokenFile != "" && !filepath.IsAbs(c.Telegram.TokenFile) {
			return errors.New("config: telegram.token_file must be an absolute path")
		}
	case BackendExec:
		if len(c.Exec.Command) == 0 {
			return errors.New("config: exec.command is required for backend \"exec\"")
		}
	case BackendPlannotator:
	default:
		return fmt.Errorf("config: backend must be local, hermes, telegram, exec or plannotator, got %q", c.Backend)
	}
	if c.HasReplyChannel() && len(c.AllowedUserIDs) == 0 {
		return errors.New("config: allowed_user_ids must list your Telegram user id, or every reply is dropped")
	}
	if _, err := c.WaitTimeout(); err != nil {
		return err
	}
	if _, err := c.BackgroundWaitTimeout(); err != nil {
		return err
	}
	return nil
}

// HasReplyChannel reports whether replies to proof come back through Telegram.
func (c Config) HasReplyChannel() bool {
	return c.Backend == BackendHermes || c.Backend == BackendTelegram
}

// WaitTimeout parses wait_timeout, defaulting to DefaultWait.
func (c Config) WaitTimeout() (time.Duration, error) {
	if c.WaitTimeoutText == "" {
		return DefaultWait, nil
	}
	d, err := time.ParseDuration(c.WaitTimeoutText)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("config: wait_timeout must be a positive duration like \"30m\", got %q", c.WaitTimeoutText)
	}
	return d, nil
}

// BackgroundWaitTimeout parses background_wait_timeout, defaulting to and
// capped at MaxBackgroundWait.
func (c Config) BackgroundWaitTimeout() (time.Duration, error) {
	if c.BackgroundWait == "" {
		return MaxBackgroundWait, nil
	}
	d, err := time.ParseDuration(c.BackgroundWait)
	if err != nil || d <= 0 || d > MaxBackgroundWait {
		return 0, fmt.Errorf("config: background_wait_timeout must be a positive duration up to %v, got %q", MaxBackgroundWait, c.BackgroundWait)
	}
	return d, nil
}

// ApprovalWords returns the configured words, or DefaultApprovalWords.
func (c Config) ApprovalWords() []string {
	if len(c.ApprovalWordList) == 0 {
		return DefaultApprovalWords
	}
	return c.ApprovalWordList
}
