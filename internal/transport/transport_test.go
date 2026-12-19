package transport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prof18/sigillum/internal/config"
)

func TestReadTokenFile(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "tok")
	if err := os.WriteFile(good, []byte(fakeToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if tok, err := ReadTokenFile(good); err != nil || tok != fakeToken {
		t.Fatalf("token = %q, err = %v", tok, err)
	}
	open := filepath.Join(dir, "open")
	if err := os.WriteFile(open, []byte(fakeToken), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadTokenFile(open); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("err = %v", err)
	}
}

func TestNewPicksBackend(t *testing.T) {
	dir := t.TempDir()
	tok := filepath.Join(dir, "tok")
	_ = os.WriteFile(tok, []byte(fakeToken), 0o600)
	env := func(k string) string {
		if k == "SIGILLUM_TELEGRAM_TOKEN" {
			return fakeToken
		}
		return ""
	}
	cases := []config.Config{
		{Backend: config.BackendHermes, Hermes: config.Hermes{ChatID: "1", TokenFile: tok}},
		{Backend: config.BackendTelegram, Telegram: config.Telegram{ChatID: "1", TokenEnv: "SIGILLUM_TELEGRAM_TOKEN"}},
		{Backend: config.BackendExec, Exec: config.Exec{Command: []string{"x"}}},
		{Backend: config.BackendPlannotator, Plannotator: config.Plannotator{Bin: "plannotator"}},
	}
	for _, cfg := range cases {
		s, err := New(cfg, "p", Deps{Getenv: env})
		if err != nil || s == nil {
			t.Fatalf("%s: %v", cfg.Backend, err)
		}
	}
	_, err := New(config.Config{Backend: config.BackendTelegram, Telegram: config.Telegram{TokenEnv: "NOPE"}}, "p", Deps{Getenv: env})
	if err == nil || !strings.Contains(err.Error(), "$NOPE") {
		t.Fatalf("err = %v", err)
	}
}

type keychainRunner struct{ args []string }

func (k *keychainRunner) Run(_ context.Context, _ []string, _, name string, args ...string) ([]byte, []byte, error) {
	k.args = append([]string{name}, args...)
	if args[2] == "missing" {
		return nil, []byte("The specified item could not be found in the keychain."), errors.New("exit status 44")
	}
	return []byte(fakeToken + "\n"), nil, nil
}

func TestKeychainToken(t *testing.T) {
	r := &keychainRunner{}
	cfg := config.Config{Backend: config.BackendHermes, Hermes: config.Hermes{ChatID: "1", TokenKeychain: "sigillum-hermes-bot"}}
	s, err := New(cfg, "p", Deps{Runner: r})
	if err != nil {
		t.Fatal(err)
	}
	if tg := s.(*Telegram); tg.Token != fakeToken {
		t.Fatalf("token = %q", tg.Token)
	}
	want := []string{"security", "find-generic-password", "-s", "sigillum-hermes-bot", "-a", "sigillum", "-w"}
	if strings.Join(r.args, " ") != strings.Join(want, " ") {
		t.Fatalf("args = %v", r.args)
	}
	cfg.Hermes.TokenKeychain = "missing"
	if _, err := New(cfg, "p", Deps{Runner: r}); err == nil || !strings.Contains(err.Error(), "keychain item \"missing\"") || strings.Contains(err.Error(), fakeToken) {
		t.Fatalf("err = %v", err)
	}
	tcfg := config.Config{Backend: config.BackendTelegram, Telegram: config.Telegram{ChatID: "1", TokenEnv: "NOPE", TokenKeychain: "sigillum-bot"}}
	if _, err := New(tcfg, "p", Deps{Runner: r, Getenv: func(string) string { return "" }}); err != nil {
		t.Fatal(err)
	}
}
