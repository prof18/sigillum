package paths

import (
	"path/filepath"
	"testing"
)

func noEnv(string) string { return "" }

func TestDefaults(t *testing.T) {
	home := t.TempDir()
	p := New(home, noEnv)
	state := filepath.Join(home, ".local", "state", "sigillum")
	cases := map[string]string{
		"Config":         filepath.Join(home, ".config", "sigillum", "config.toml"),
		"State":          state,
		"Proofs":         filepath.Join(state, "proofs"),
		"Inbox":          filepath.Join(state, "inbox", "p1"),
		"Sessions":       filepath.Join(state, "sessions"),
		"Repos":          filepath.Join(state, "repos"),
		"Captures":       filepath.Join(state, "captures"),
		"Recordings":     filepath.Join(state, "recordings"),
		"Memory":         filepath.Join(state, "capture-memory.json"),
		"Threads":        filepath.Join(state, "threads.json"),
		"TelegramOffset": filepath.Join(state, "telegram-offset"),
		"TopicsLock":     filepath.Join(state, "topics.lock"),
		"Log":            filepath.Join(state, "sigillum.log"),
		"WaitLock":       filepath.Join(state, "waits", "p1.lock"),
		"WakeLock":       filepath.Join(state, "waits", "p1.wake.lock"),
		"WakeLogs":       filepath.Join(state, "wake"),
	}
	got := map[string]string{
		"Config":         p.Config,
		"State":          p.State,
		"Proofs":         p.Proofs(),
		"Inbox":          p.Inbox("p1"),
		"Sessions":       p.Sessions(),
		"Repos":          p.Repos(),
		"Captures":       p.Captures(),
		"Recordings":     p.Recordings(),
		"Memory":         p.Memory(),
		"Threads":        p.Threads(),
		"TelegramOffset": p.TelegramOffset(),
		"TopicsLock":     p.TopicsLock(),
		"Log":            p.Log(),
		"WaitLock":       p.WaitLock("p1"),
		"WakeLock":       p.WakeLock("p1"),
		"WakeLogs":       p.WakeLogs(),
	}
	for name, want := range cases {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
	if p.Home != home {
		t.Errorf("Home = %q", p.Home)
	}
}

func TestEnvOverrides(t *testing.T) {
	home := t.TempDir()
	env := map[string]string{EnvConfig: "/cfg/x.toml", EnvStateDir: "/state"}
	p := New(home, func(k string) string { return env[k] })
	if p.Config != "/cfg/x.toml" {
		t.Errorf("Config = %q", p.Config)
	}
	if p.State != "/state" || p.Proofs() != "/state/proofs" {
		t.Errorf("State = %q, Proofs = %q", p.State, p.Proofs())
	}
}
