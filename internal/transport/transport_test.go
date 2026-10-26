package transport

import (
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
