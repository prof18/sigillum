package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain clears the desktop app's session marker so every test in this
// package behaves the same whether or not it happens to be run from inside a
// scheduled session, where the hooks now bail out early.
func TestMain(m *testing.M) {
	_ = os.Unsetenv("CLAUDE_CODE_HOST_SESSION_ID")
	_ = os.Unsetenv("CLAUDE_CODE_HOST_SCHEDULED_RUN")
	os.Exit(m.Run())
}

// writeHostRecord writes the app's record for session "local_abc" under
// account "acct" and organization "org".
func writeHostRecord(t *testing.T, home, body string) {
	t.Helper()
	dir := filepath.Join(home, "Library", "Application Support", "Claude", "claude-code-sessions", "acct", "org")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "local_abc.json"), []byte(body), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestUnattendedSessionScheduledTask(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CODE_HOST_SESSION_ID", "local_abc")
	t.Setenv("CLAUDE_CODE_ACCOUNT_UUID", "acct")
	t.Setenv("CLAUDE_CODE_ORGANIZATION_UUID", "org")
	writeHostRecord(t, home,
		`{"scheduledTaskId":"feedflow-daily-triage","cwd":"/x"}`)

	task, ok := unattendedSession()
	if !ok {
		t.Fatal("want unattended")
	}
	if task != "feedflow-daily-triage" {
		t.Fatalf("task = %q", task)
	}
}

func TestUnattendedSessionFindsRecordWithoutAccountIDs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CODE_HOST_SESSION_ID", "local_abc")
	t.Setenv("CLAUDE_CODE_ACCOUNT_UUID", "")
	t.Setenv("CLAUDE_CODE_ORGANIZATION_UUID", "")
	writeHostRecord(t, home, `{"scheduledTaskId":"weekly"}`)

	if task, ok := unattendedSession(); !ok || task != "weekly" {
		t.Fatalf("task = %q, ok = %v", task, ok)
	}
}

func TestUnattendedSessionInteractive(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CODE_HOST_SESSION_ID", "local_abc")
	t.Setenv("CLAUDE_CODE_ACCOUNT_UUID", "acct")
	t.Setenv("CLAUDE_CODE_ORGANIZATION_UUID", "org")
	writeHostRecord(t, home, `{"cwd":"/x","model":"opus"}`)

	if task, ok := unattendedSession(); ok {
		t.Fatalf("interactive session treated as unattended (task %q)", task)
	}
}

func TestUnattendedSessionNoHostID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CODE_HOST_SESSION_ID", "")

	if _, ok := unattendedSession(); ok {
		t.Fatal("no host session id: want attended")
	}
}

func TestUnattendedSessionMissingRecord(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CODE_HOST_SESSION_ID", "local_missing")
	t.Setenv("CLAUDE_CODE_ACCOUNT_UUID", "acct")
	t.Setenv("CLAUDE_CODE_ORGANIZATION_UUID", "org")

	if _, ok := unattendedSession(); ok {
		t.Fatal("missing record: want attended, so hooks keep working")
	}
}

func TestUnattendedSessionMalformedRecord(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CODE_HOST_SESSION_ID", "local_abc")
	t.Setenv("CLAUDE_CODE_ACCOUNT_UUID", "acct")
	t.Setenv("CLAUDE_CODE_ORGANIZATION_UUID", "org")
	writeHostRecord(t, home, "{not json")

	if _, ok := unattendedSession(); ok {
		t.Fatal("malformed record: want attended")
	}
}

// The app marks scheduled runs in the environment. That flag must win even
// when the session record cannot be read: the app rewrites the record while
// the hooks start, and a half-written read used to leave the rewake listener
// running and the scheduled session stuck before its first turn.
func TestUnattendedSessionScheduledRunFlagWithoutRecord(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CODE_HOST_SESSION_ID", "local_abc")
	t.Setenv("CLAUDE_CODE_HOST_SCHEDULED_RUN", "1")
	t.Setenv("CLAUDE_CODE_ACCOUNT_UUID", "acct")
	t.Setenv("CLAUDE_CODE_ORGANIZATION_UUID", "org")

	task, ok := unattendedSession()
	if !ok {
		t.Fatal("scheduled-run flag: want unattended")
	}
	if task != "scheduled" {
		t.Fatalf("task = %q, want the generic name when the record is unreadable", task)
	}
}

func TestUnattendedSessionScheduledRunFlagMalformedRecord(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CODE_HOST_SESSION_ID", "local_abc")
	t.Setenv("CLAUDE_CODE_HOST_SCHEDULED_RUN", "1")
	t.Setenv("CLAUDE_CODE_ACCOUNT_UUID", "acct")
	t.Setenv("CLAUDE_CODE_ORGANIZATION_UUID", "org")
	writeHostRecord(t, home, `{"scheduledTaskId":"feedflow-dai`)

	if _, ok := unattendedSession(); !ok {
		t.Fatal("scheduled-run flag with a half-written record: want unattended")
	}
}

func TestUnattendedSessionScheduledRunFlagNamesTask(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CODE_HOST_SESSION_ID", "local_abc")
	t.Setenv("CLAUDE_CODE_HOST_SCHEDULED_RUN", "1")
	t.Setenv("CLAUDE_CODE_ACCOUNT_UUID", "acct")
	t.Setenv("CLAUDE_CODE_ORGANIZATION_UUID", "org")
	writeHostRecord(t, home, `{"scheduledTaskId":"weekly"}`)

	if task, ok := unattendedSession(); !ok || task != "weekly" {
		t.Fatalf("task = %q, ok = %v", task, ok)
	}
}
