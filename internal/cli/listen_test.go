package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestListenNeedsTelegramBackend(t *testing.T) {
	d := sendDeps(t, hermesConfig, &fakeSender{})
	var errOut strings.Builder
	d.Stderr = &errOut
	if code := Execute(d, []string{"listen"}); code != ExitErr || !strings.Contains(errOut.String(), `backend = "telegram"`) {
		t.Fatalf("exit = %d, stderr = %q", code, errOut.String())
	}
}

func TestInstallListener(t *testing.T) {
	d, out, _ := testDeps(t)
	d.Exe = "/opt/homebrew/bin/sigillum"
	if code := Execute(d, []string{"install", "listener"}); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	plist := filepath.Join(d.Paths.Home, "Library", "LaunchAgents", "com.prof18.sigillum.listen.plist")
	if !strings.Contains(out.String(), "launchctl bootstrap gui/") || !strings.Contains(out.String(), plist) {
		t.Fatalf("out = %q", out.String())
	}
	if code := Execute(d, []string{"uninstall", "listener"}); code != ExitOK || !strings.Contains(out.String(), "launchctl bootout gui/") {
		t.Fatalf("uninstall exit = %d, out = %q", code, out.String())
	}
}
