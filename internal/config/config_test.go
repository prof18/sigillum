package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prof18/sigillum/internal/paths"
)

func pathsWith(t *testing.T, body string) paths.Paths {
	t.Helper()
	home := t.TempDir()
	p := paths.New(home, func(string) string { return "" })
	if body != "" {
		if err := os.MkdirAll(filepath.Dir(p.Config), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p.Config, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func TestMissingFileGivesDefaults(t *testing.T) {
	cfg, err := Load(pathsWith(t, ""))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Backend != BackendLocal {
		t.Errorf("Backend = %q", cfg.Backend)
	}
	if cfg.Exists {
		t.Error("Exists = true for a missing file")
	}
	d, err := cfg.WaitTimeout()
	if err != nil || d != 30*time.Minute {
		t.Errorf("WaitTimeout = %v, %v", d, err)
	}
	if d, err := cfg.BackgroundWaitTimeout(); err != nil || d != 115*time.Minute {
		t.Errorf("BackgroundWaitTimeout = %v, %v", d, err)
	}
	if cfg.Wake.Disabled || cfg.Wake.Command("claude")[0] != "claude" || cfg.Wake.Command("manual") != nil {
		t.Errorf("Wake = %+v", cfg.Wake)
	}
	words := cfg.ApprovalWords()
	if len(words) != len(DefaultApprovalWords) || words[0] != "placet" {
		t.Errorf("ApprovalWords = %v", words)
	}
}

func TestLocalBackendValidatesWithoutTelegram(t *testing.T) {
	cfg, err := Load(pathsWith(t, "backend = \"local\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
}

func TestFileWithoutBackendDefaultsToLocal(t *testing.T) {
	cfg, err := Load(pathsWith(t, "wait_timeout = \"5m\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Exists || cfg.Backend != BackendLocal {
		t.Errorf("Exists = %v, Backend = %q", cfg.Exists, cfg.Backend)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
}

func TestHasReplyChannel(t *testing.T) {
	want := map[string]bool{BackendHermes: true, BackendTelegram: true, BackendExec: false, BackendLocal: false}
	for backend, ok := range want {
		if got := (Config{Backend: backend}).HasReplyChannel(); got != ok {
			t.Errorf("HasReplyChannel(%q) = %v, want %v", backend, got, ok)
		}
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name, body, wantErr string
	}{
		{"unknown backend", "backend = \"sms\"\n", "backend"},
		{"hermes without chat", "backend = \"hermes\"\nallowed_user_ids = [222222222]\n", "hermes.chat_id"},
		{"hermes without token file", "backend = \"hermes\"\nallowed_user_ids = [222222222]\n[hermes]\nchat_id = \"111111111\"\n", "hermes.token_file"},
		{"hermes relative token file", "backend = \"hermes\"\nallowed_user_ids = [222222222]\n[hermes]\nchat_id = \"111111111\"\ntoken_file = \"tok\"\n", "hermes.token_file"},
		{"telegram without chat", "backend = \"telegram\"\nallowed_user_ids = [222222222]\n", "telegram.chat_id"},
		{"exec without command", "backend = \"exec\"\n", "exec.command"},
		{"hermes without allowlist", "backend = \"hermes\"\n[hermes]\nchat_id = \"111111111\"\ntoken_file = \"/tmp/t\"\n", "allowed_user_ids"},
		{"telegram without allowlist", "backend = \"telegram\"\n[telegram]\nchat_id = \"111111111\"\n", "allowed_user_ids"},
		{"background wait over two hours", "backend = \"exec\"\nbackground_wait_timeout = \"3h\"\n[exec]\ncommand = [\"/bin/true\"]\n", "background_wait_timeout"},
		{"bad wait", "backend = \"exec\"\nwait_timeout = \"soon\"\n[exec]\ncommand = [\"/bin/true\"]\n", "wait_timeout"},
		{"relative token file", "backend = \"telegram\"\nallowed_user_ids = [222222222]\n[telegram]\nchat_id = \"111111111\"\ntoken_file = \"token\"\n", "token_file"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := Load(pathsWith(t, c.body))
			if err != nil {
				t.Fatal(err)
			}
			err = cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("Validate() = %v, want error naming %q", err, c.wantErr)
			}
		})
	}
}

func TestFullFileRoundTrips(t *testing.T) {
	body := `backend = "telegram"
allowed_user_ids = [222222222]
approval_words = ["ok"]
wait_timeout = "5m"
background_wait_timeout = "90m"
disabled_projects = ["/tmp/a"]
helper_app = "/Applications/SigillumCapture.app"
stt_command = ["/usr/local/bin/stt", "{file}"]

[hermes]
bin = "hermes"
chat_id = "111111111"

[telegram]
token_env = "SIGILLUM_TELEGRAM_TOKEN"
token_file = "/tmp/token"
chat_id = "111111111"

[exec]
command = ["/bin/echo", "{file}"]

[wake]
codex = ["/opt/codex", "exec", "resume", "{session}", "{prompt}"]

[topics]
myapp = "4242"
`
	cfg, err := Load(pathsWith(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if !cfg.Exists || cfg.Telegram.ChatID != "111111111" || cfg.Topics["myapp"] != "4242" || cfg.AllowedUserIDs[0] != 222222222 {
		t.Errorf("unexpected config: %+v", cfg)
	}
	if d, _ := cfg.WaitTimeout(); d != 5*time.Minute {
		t.Errorf("WaitTimeout = %v", d)
	}
	if d, _ := cfg.BackgroundWaitTimeout(); d != 90*time.Minute {
		t.Errorf("BackgroundWaitTimeout = %v", d)
	}
	if c := cfg.Wake.Command("codex"); c[0] != "/opt/codex" {
		t.Errorf("Wake codex = %v", c)
	}
	if c := cfg.Wake.Command("pi"); c[0] != "pi" {
		t.Errorf("Wake pi = %v", c)
	}
	if w := cfg.ApprovalWords(); len(w) != 1 || w[0] != "ok" {
		t.Errorf("ApprovalWords = %v", w)
	}
	if cfg.Telegram.TokenFile != "/tmp/token" || len(cfg.STTCommand) != 2 || cfg.Hermes.Bin != "hermes" {
		t.Errorf("unexpected config: %+v", cfg)
	}
}

func TestKeychainSatisfiesHermesToken(t *testing.T) {
	cfg, err := Load(pathsWith(t, "backend = \"hermes\"\nallowed_user_ids = [222222222]\n[hermes]\nchat_id = \"111111111\"\ntoken_keychain = \"sigillum-hermes-bot\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestHermesBinDefault(t *testing.T) {
	cfg, err := Load(pathsWith(t, "backend = \"hermes\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Hermes.Bin != "hermes" {
		t.Errorf("Hermes.Bin = %q", cfg.Hermes.Bin)
	}
}

func TestParseErrorIsReturned(t *testing.T) {
	if _, err := Load(pathsWith(t, "backend = \n")); err == nil {
		t.Fatal("want parse error")
	}
}

func TestExampleConfigValidates(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "config.example.toml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(pathsWith(t, string(data)))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}
