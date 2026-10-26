package install

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestListenerInstallAndUninstall(t *testing.T) {
	e, r, out := testEnv(t)
	if err := Listener(e); err != nil {
		t.Fatal(err)
	}
	plist := filepath.Join(e.Paths.Home, "Library", "LaunchAgents", "com.prof18.sigillum.listen.plist")
	if _, err := exec.LookPath("/usr/bin/plutil"); err != nil {
		t.Skip("plutil not available")
	}
	data, err := exec.CommandContext(t.Context(), "/usr/bin/plutil", "-convert", "json", "-o", "-", plist).Output()
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Label                string
		ProgramArguments     []string
		RunAtLoad            bool
		KeepAlive            bool
		StandardOutPath      string
		StandardErrorPath    string
		EnvironmentVariables map[string]string
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(e.Paths.State, "listen.log")
	if got.Label != "com.prof18.sigillum.listen" || strings.Join(got.ProgramArguments, " ") != testBin+" listen" ||
		!got.RunAtLoad || !got.KeepAlive || got.StandardOutPath != log || got.StandardErrorPath != log ||
		got.EnvironmentVariables["SIGILLUM_CONFIG"] != e.Paths.Config || got.EnvironmentVariables["SIGILLUM_STATE_DIR"] != e.Paths.State {
		t.Fatalf("plist = %+v", got)
	}
	// launchd opens the log before exec; its directory must exist.
	if !exists(t, e.Paths.State) {
		t.Fatal("state dir not created")
	}
	uid := os.Getuid()
	if !strings.Contains(out.String(), fmt.Sprintf("launchctl bootstrap gui/%d %s\n", uid, plist)) {
		t.Fatalf("out = %q", out.String())
	}
	if len(r.calls) != 0 {
		t.Fatalf("ran %v; launchctl is the user's to run", r.calls)
	}

	out.Reset()
	if err := UninstallListener(e); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), fmt.Sprintf("launchctl bootout gui/%d/com.prof18.sigillum.listen\n", uid)) {
		t.Fatalf("out = %q", out.String())
	}
	if exists(t, plist) {
		t.Fatal("plist left behind")
	}

	out.Reset()
	if err := UninstallListener(e); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "listener not installed") {
		t.Fatalf("out = %q", out.String())
	}
}

func TestListenerPlistEscapesPaths(t *testing.T) {
	e, _, _ := testEnv(t)
	e.Bin = "/opt/a&b <c>/sigillum"
	if err := Listener(e); err != nil {
		t.Fatal(err)
	}
	plist := filepath.Join(e.Paths.Home, "Library", "LaunchAgents", "com.prof18.sigillum.listen.plist")
	data, err := exec.CommandContext(t.Context(), "/usr/bin/plutil", "-extract", "ProgramArguments.0", "raw", "-o", "-", plist).Output()
	if err != nil || strings.TrimSpace(string(data)) != e.Bin {
		t.Fatalf("ProgramArguments.0 = %q %v", data, err)
	}
}
