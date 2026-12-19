// Package transport delivers proof media to the user.
package transport

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/prof18/sigillum/internal/config"
	"github.com/prof18/sigillum/internal/execx"
	"github.com/prof18/sigillum/internal/media"
)

// DefaultBaseURL is the Telegram Bot API endpoint.
const DefaultBaseURL = "https://api.telegram.org"

// Result lists the messages that were posted.
type Result struct {
	MessageIDs []string
	// ThreadID is the Inbox thread the proof opened (plannotator backend).
	ThreadID string
}

// Sender posts proof. Send returns the ids already posted even when it fails.
type Sender interface {
	// CreateTopic creates a topic named name and returns its thread id; "" when
	// the backend has no topics.
	CreateTopic(ctx context.Context, name string) (string, error)
	Send(ctx context.Context, threadID string, files []media.File, caption string) (Result, error)
}

// Reactor is implemented by senders that can react to a message, such as a
// reply the user wrote.
type Reactor interface {
	React(ctx context.Context, messageID, emoji string) error
}

// Deps are the outside resources a sender may use.
type Deps struct {
	Runner  execx.Runner
	HTTP    *http.Client
	Getenv  func(string) string
	BaseURL string
	// ProjectPath is the main repository root, used by the plannotator
	// backend to file every worktree's proof under one Inbox project.
	ProjectPath string
}

// New picks the sender for cfg.Backend. project is used by the exec and
// plannotator backends.
func New(cfg config.Config, project string, d Deps) (Sender, error) {
	base := d.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	if d.HTTP == nil {
		d.HTTP = http.DefaultClient
	}
	switch cfg.Backend {
	case config.BackendLocal:
		return &Local{Open: cfg.Local.Open, Runner: d.Runner}, nil
	case config.BackendHermes:
		var token string
		var err error
		if cfg.Hermes.TokenKeychain != "" {
			token, err = ReadKeychain(d.Runner, cfg.Hermes.TokenKeychain)
		} else {
			token, err = ReadTokenFile(cfg.Hermes.TokenFile)
		}
		if err != nil {
			return nil, err
		}
		return &Telegram{BaseURL: base, Token: token, ChatID: cfg.Hermes.ChatID, HTTP: d.HTTP}, nil
	case config.BackendTelegram:
		token, err := TelegramToken(cfg, d.Runner, d.Getenv)
		if err != nil {
			return nil, err
		}
		return &Telegram{BaseURL: base, Token: token, ChatID: cfg.Telegram.ChatID, HTTP: d.HTTP}, nil
	case config.BackendExec:
		return &Exec{Command: cfg.Exec.Command, Project: project, Runner: d.Runner}, nil
	case config.BackendPlannotator:
		return &Plannotator{Bin: cfg.Plannotator.Bin, Project: project, ProjectPath: d.ProjectPath, Runner: d.Runner}, nil
	default:
		return nil, fmt.Errorf("unknown backend %q", cfg.Backend)
	}
}

// TelegramToken resolves the telegram backend's bot token: the environment
// variable named by token_env, else the Keychain item, else the token file.
func TelegramToken(cfg config.Config, r execx.Runner, getenv func(string) string) (string, error) {
	token := ""
	if getenv != nil {
		token = strings.TrimSpace(getenv(cfg.Telegram.TokenEnv))
	}
	if token == "" && cfg.Telegram.TokenKeychain != "" {
		var err error
		if token, err = ReadKeychain(r, cfg.Telegram.TokenKeychain); err != nil {
			return "", err
		}
	}
	if token == "" && cfg.Telegram.TokenFile != "" {
		var err error
		if token, err = ReadTokenFile(cfg.Telegram.TokenFile); err != nil {
			return "", err
		}
	}
	if token == "" {
		return "", fmt.Errorf("set $%s to your bot token, or telegram.token_keychain or telegram.token_file", cfg.Telegram.TokenEnv)
	}
	return token, nil
}

// ReadTokenFile reads a one-line token from a file nobody else can read.
func ReadTokenFile(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("token file %s must not be readable by group or others (chmod 600)", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("token file: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", errors.New("token file is empty")
	}
	return token, nil
}

// ReadKeychain reads a token stored with
// `security add-generic-password -s <service> -a sigillum -w`.
func ReadKeychain(r execx.Runner, service string) (string, error) {
	out, _, err := r.Run(context.Background(), nil, "", "security", "find-generic-password", "-s", service, "-a", "sigillum", "-w")
	if err != nil {
		return "", fmt.Errorf("keychain item %q not found or not readable: %w", service, err)
	}
	token := strings.TrimSpace(string(out))
	if token == "" {
		return "", fmt.Errorf("keychain item %q is empty", service)
	}
	return token, nil
}
