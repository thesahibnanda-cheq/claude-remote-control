package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

var testHome string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ai_hooks_home")
	if err != nil {
		panic(err)
	}
	testHome = dir
	os.Setenv("HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type exitEntry struct {
	Title string `json:"title"`
	Time  string `json:"time"`
}

func exitSessions(t *testing.T) map[string]exitEntry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(testHome, ".claude", "exit_session.json"))
	if err != nil {
		t.Fatalf("read exit_session.json: %v", err)
	}
	got := map[string]exitEntry{}
	if got, err = jsonUtils.FromStringToObject[map[string]exitEntry](string(data)); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRunRecordsExit(t *testing.T) {
	cases := map[string]struct {
		argv  []string
		stdin string
	}{
		"flag onExit":        {[]string{"-agent", "claude", "-hookName", "onExit"}, `{"session_id":"s-flag"}`},
		"flag OnExitHook":    {[]string{"-agent", "Claude", "-hookName", "OnExitHook"}, `{"session_id":"s-canonical"}`},
		"from hook_event":    {[]string{"-agent", "claude"}, `{"session_id":"s-event","hook_event_name":"SessionEnd","reason":"prompt_input_exit"}`},
		"extra args ignored": {[]string{"-agent", "claude", "-hookName", "onExit", "x", "y"}, `{"session_id":"s-args"}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := run(tc.argv, strings.NewReader(tc.stdin), io.Discard, &stderr); code != exitOK {
				t.Fatalf("code = %d, stderr = %q", code, stderr.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("unexpected stderr %q", stderr.String())
			}
		})
	}

	got := exitSessions(t)
	for _, id := range []string{"s-flag", "s-canonical", "s-event", "s-args"} {
		if got[id].Time == "" {
			t.Errorf("session %s not recorded in %v", id, got)
		}
	}
}

func TestRunLifecycleRecoversKilledSession(t *testing.T) {
	dir := filepath.Join(testHome, ".claude")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(dir, "killed.jsonl")
	if err := os.WriteFile(transcript, []byte(`{"type":"ai-title","aiTitle":"Killed chat","sessionId":"killed-1"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lastWrite := time.Date(2026, 11, 25, 22, 30, 0, 0, time.Local)
	if err := os.Chtimes(transcript, lastWrite, lastWrite); err != nil {
		t.Fatal(err)
	}
	seed := fmt.Sprintf(`{"killed-1":{"pid":%d,"started_at":"2026-11-25T20:00:00Z","transcript_path":%q}}`, dead.Process.Pid, transcript)
	if err := os.WriteFile(filepath.Join(dir, "running_sessions.json"), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	steps := []struct{ argv, stdin string }{
		{"SessionStart", `{"session_id":"life-1","hook_event_name":"SessionStart","source":"startup","cwd":"/tmp"}`},
		{"SessionEnd", `{"session_id":"life-1","hook_event_name":"SessionEnd","reason":"other"}`},
	}
	for i, step := range steps {
		var stderr bytes.Buffer
		if code := run([]string{"-agent", "claude"}, strings.NewReader(step.stdin), io.Discard, &stderr); code != exitOK {
			t.Fatalf("%s: code = %d, stderr = %q", step.argv, code, stderr.String())
		}
		running := map[string]map[string]any{}
		data, err := os.ReadFile(filepath.Join(dir, "running_sessions.json"))
		if err != nil {
			t.Fatal(err)
		}
		if running, err = jsonUtils.FromStringToObject[map[string]map[string]any](string(data)); err != nil {
			t.Fatal(err)
		}
		if _, ok := running["killed-1"]; ok {
			t.Fatalf("after %s: killed session still marked running", step.argv)
		}
		_, live := running["life-1"]
		if i == 0 && !live {
			t.Fatalf("after SessionStart: life-1 not marked running: %v", running)
		}
		if i == 1 && live {
			t.Fatalf("after SessionEnd: life-1 still marked running")
		}
	}

	got := exitSessions(t)
	if got["killed-1"].Time != lastWrite.Format(time.RFC3339) || got["killed-1"].Title != "Killed chat" {
		t.Errorf("killed-1 = %+v, want title Killed chat and transcript mtime %s", got["killed-1"], lastWrite.Format(time.RFC3339))
	}
	if got["life-1"].Time == "" {
		t.Errorf("life-1 exit not recorded: %v", got)
	}
}

func TestRunFailures(t *testing.T) {
	cases := map[string]struct {
		argv    []string
		stdin   string
		wantErr string
	}{
		"no agent":        {[]string{"-hookName", "onExit"}, `{"session_id":"s"}`, "-agent is required"},
		"unknown agent":   {[]string{"-agent", "codex", "-hookName", "onExit"}, `{"session_id":"s"}`, `unknown agent "codex"`},
		"unknown hook":    {[]string{"-agent", "claude", "-hookName", "nope"}, `{"session_id":"s"}`, `"nope" is not registered`},
		"no hook name":    {[]string{"-agent", "claude"}, `{"session_id":"s"}`, "no -hookName"},
		"empty stdin":     {[]string{"-agent", "claude", "-hookName", "onExit"}, "  ", "stdin is empty"},
		"bad json":        {[]string{"-agent", "claude", "-hookName", "onExit"}, `{"session_id":`, "not valid JSON"},
		"json null":       {[]string{"-agent", "claude", "-hookName", "onExit"}, `null`, "must be an object"},
		"json array":      {[]string{"-agent", "claude", "-hookName", "onExit"}, `[1]`, "not valid JSON"},
		"no session id":   {[]string{"-agent", "claude", "-hookName", "onExit"}, `{}`, "session_id"},
		"bad timeout":     {[]string{"-agent", "claude", "-timeout", "0s"}, `{"session_id":"s"}`, "-timeout must be positive"},
		"unknown flag":    {[]string{"-agent", "claude", "-bogus"}, `{"session_id":"s"}`, "-bogus"},
		"json alone":      {[]string{"-agent", "claude", "--json"}, `{"session_id":"s"}`, "--json needs --oldSession"},
		"stdin too large": {[]string{"-agent", "claude", "-hookName", "onExit"}, strings.Repeat(" ", maxStdinBytes+1), "larger than"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := run(tc.argv, strings.NewReader(tc.stdin), io.Discard, &stderr); code != exitFailure {
				t.Fatalf("code = %d, want %d", code, exitFailure)
			}
			if !strings.Contains(stderr.String(), tc.wantErr) {
				t.Fatalf("stderr = %q, want it to contain %q", stderr.String(), tc.wantErr)
			}
		})
	}
}

func TestRunOldSessionNoneYet(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-agent", "claude", "--oldSession"}, strings.NewReader(""), &stdout, &stderr); code != exitOK {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "No old Claude sessions yet.") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRunOldSessionJSONNoneYet(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-agent", "claude", "--oldSession", "--json"}, strings.NewReader(""), &stdout, &stderr); code != exitOK {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	if stdout.String() != "[]\n" {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRunOldSessionOtherAgent(t *testing.T) {
	agents["other"] = agents["claude"]
	defer delete(agents, "other")
	var stderr bytes.Buffer
	if code := run([]string{"-agent", "other", "--oldSession"}, strings.NewReader(""), io.Discard, &stderr); code != exitFailure {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(stderr.String(), "only supported for the claude agent") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRunHelp(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{"-h"}, strings.NewReader(""), io.Discard, &stderr); code != exitOK {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(stderr.String(), "Usage:") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestRunInstallAndUninstallSettings(t *testing.T) {
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(settingsPath, []byte(`{"model":"opus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err = filepath.EvalSymlinks(program)
	if err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"install-settings", "-settings", settingsPath}, strings.NewReader(""), &stdout, &stderr); code != exitOK {
		t.Fatalf("install code = %d, stderr = %q", code, stderr.String())
	}
	data, _ := os.ReadFile(settingsPath)
	if !strings.Contains(string(data), program+" -agent claude") || !strings.Contains(string(data), `"model": "opus"`) {
		t.Fatalf("settings after install:\n%s", data)
	}
	if !strings.Contains(stdout.String(), "added") {
		t.Errorf("stdout = %q", stdout.String())
	}

	stdout.Reset()
	if code := run([]string{"install-settings", "-settings", settingsPath}, strings.NewReader(""), &stdout, &stderr); code != exitOK {
		t.Fatalf("second install code = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "already") {
		t.Errorf("stdout = %q", stdout.String())
	}

	stdout.Reset()
	if code := run([]string{"uninstall-settings", "-settings", settingsPath}, strings.NewReader(""), &stdout, &stderr); code != exitOK {
		t.Fatalf("uninstall code = %d, stderr = %q", code, stderr.String())
	}
	data, _ = os.ReadFile(settingsPath)
	if strings.Contains(string(data), "ai_hooks") || !strings.Contains(string(data), `"model": "opus"`) {
		t.Fatalf("settings after uninstall:\n%s", data)
	}
	if !strings.Contains(stdout.String(), "removed") {
		t.Errorf("stdout = %q", stdout.String())
	}
}

func TestRunSettingsDefaultsToClaudeFolder(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"install-settings"}, strings.NewReader(""), &stdout, &stderr); code != exitOK {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(testHome, ".claude", "settings.json")); err != nil {
		t.Fatalf("settings were not written to the test home: %v", err)
	}
	if code := run([]string{"uninstall-settings"}, strings.NewReader(""), &stdout, &stderr); code != exitOK {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
}

func TestRunSettingsFailures(t *testing.T) {
	broken := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(broken, []byte(`{"hooks": []}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		argv []string
		want string
	}{
		"broken settings":  {[]string{"install-settings", "-settings", broken}, "not in the expected shape"},
		"extra argument":   {[]string{"uninstall-settings", "extra"}, "unexpected argument"},
		"unknown flag":     {[]string{"install-settings", "-nope"}, "flag provided but not defined"},
		"broken uninstall": {[]string{"uninstall-settings", "-settings", broken}, "not in the expected shape"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := run(tc.argv, strings.NewReader(""), io.Discard, &stderr); code != exitFailure {
				t.Fatalf("code = %d, want %d", code, exitFailure)
			}
			if !strings.Contains(stderr.String(), tc.want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tc.want)
			}
		})
	}
}
