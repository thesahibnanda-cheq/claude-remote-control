package receiverService

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

func TestExecutePrompt_RejectsInvalidRequests(t *testing.T) {
	tests := []struct {
		name string
		req  ExecutePromptRequest
		want error
	}{
		{"missing session", ExecutePromptRequest{Prompt: "hello"}, ErrSessionIDRequired},
		{"missing prompt", ExecutePromptRequest{SessionID: testSessionID}, ErrPromptRequired},
		{"blank prompt", ExecutePromptRequest{SessionID: testSessionID, Prompt: " \n\t"}, ErrPromptRequired},
		{"blank plan prompt", ExecutePromptRequest{SessionID: testSessionID, Prompt: " ", IsPlanMode: true}, ErrPromptRequired},
		{"plan with bypass", ExecutePromptRequest{SessionID: testSessionID, Prompt: "hello", IsPlanMode: true, IsDangerouslyByPassPermission: true}, ErrPlanModeWithBypassPermission},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewService().ExecutePrompt(context.Background(), tt.req); !errors.Is(err, tt.want) {
				t.Errorf("got error %v, want %v", err, tt.want)
			}
		})
	}
}

const (
	shiftTab       = "\x1b[Z"
	testSessionID  = "11111111-1111-4111-8111-111111111111"
	otherSessionID = "22222222-2222-4222-8222-222222222222"
)

var clearedInput = "\x05" + strings.Repeat("\x15", 20)

func startSession(t *testing.T, name, script string) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	if output, err := exec.Command("tmux", "new-session", "-d", "-s", name, "-x", "120", "-y", "30", script).CombinedOutput(); err != nil {
		t.Fatalf("start session: %v: %s", err, output)
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "kill-session", "-t", "="+name).Run() })
	time.Sleep(500 * time.Millisecond)
}

func listSessions(t *testing.T, sessions ...claudeUtils.LiveSession) {
	t.Helper()
	listing, err := jsonUtils.FromObjectToString(sessions)
	if err != nil {
		t.Fatalf("build listing: %v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "listing"), []byte(listing), 0o600); err != nil {
		t.Fatalf("write listing: %v", err)
	}
	script := "#!/bin/sh\n[ \"$*\" = 'agents --json' ] && cat '" + filepath.Join(dir, "listing") + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o700); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func panePID(t *testing.T, name string) int {
	t.Helper()
	output, err := exec.Command("tmux", "display-message", "-p", "-t", "="+name+":", "#{pane_pid}").Output()
	if err != nil {
		t.Fatalf("read pane pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(output)))
	if err != nil {
		t.Fatalf("parse pane pid: %v", err)
	}
	return pid
}

func TestMain(m *testing.M) {
	if modes := os.Getenv("FAKE_CLAUDE_MODES"); modes != "" {
		runFakeClaude(strings.Split(modes, "|"), os.Getenv("FAKE_CLAUDE_INPUT"))
		return
	}
	config, err := os.MkdirTemp("", "receiver-config")
	if err != nil {
		panic(err)
	}
	os.Setenv("CLAUDE_CONFIG_DIR", config)
	code := m.Run()
	os.RemoveAll(config)
	os.Exit(code)
}

func runFakeClaude(modes []string, inputPath string) {
	input, err := os.Create(inputPath)
	if err != nil {
		panic(err)
	}
	draw := func(mode string) { fmt.Printf("\x1b[2J\x1b[Hready\r\n\r\n%s (shift+tab to cycle)", mode) }
	fmt.Print("\x1b[?2004h")
	draw(modes[0])
	current := 0
	buffer := make([]byte, 1<<16)
	for {
		n, err := os.Stdin.Read(buffer)
		if err != nil {
			return
		}
		received := string(buffer[:n])
		if presses := strings.Count(received, shiftTab); presses > 0 {
			current = (current + presses) % len(modes)
			draw(modes[current])
		}
		_, _ = input.WriteString(received)
	}
}

func startRecorder(t *testing.T, name string, modes ...string) string {
	t.Helper()
	if len(modes) == 0 {
		modes = []string{"manual mode on"}
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("find test binary: %v", err)
	}
	path := filepath.Join(t.TempDir(), "input")
	startSession(t, name, fmt.Sprintf("stty raw -echo; FAKE_CLAUDE_MODES='%s' FAKE_CLAUDE_INPUT='%s' exec '%s'", strings.Join(modes, "|"), path, executable))
	return path
}

func readInput(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read input: %v", err)
	}
	return string(data)
}

func TestExecutePrompt_SendsPrompt(t *testing.T) {
	tests := []struct {
		name string
		req  ExecutePromptRequest
		want string
	}{
		{"single line", ExecutePromptRequest{Prompt: "fix the test"}, "\x1b[200~fix the test\x1b[201~\r"},
		{"multiple lines are submitted once", ExecutePromptRequest{Prompt: "one\r\ntwo\nthree\n"}, "\x1b[200~one\rtwo\rthree\x1b[201~\r"},
		{"special characters", ExecutePromptRequest{Prompt: `-x $HOME "q" 'q' && * आशा;`}, "\x1b[200~-x $HOME \"q\" 'q' && * आशा;\x1b[201~\r"},
		{"control characters are removed", ExecutePromptRequest{Prompt: "a\x1b[201~\x03b"}, "\x1b[200~a[201~b\x1b[201~\r"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := startRecorder(t, "receiver-test")
			listSessions(t, claudeUtils.LiveSession{PID: panePID(t, "receiver-test"), SessionID: testSessionID, Status: "idle"})
			tt.req.SessionID = testSessionID
			before := time.Now().Truncate(time.Millisecond)
			res, err := NewService().ExecutePrompt(context.Background(), tt.req)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if res.SentAt.Before(before) || res.SentAt.After(time.Now()) || res.SentAt.Nanosecond()%int(time.Millisecond) != 0 {
				t.Errorf("got send time %v, want a whole millisecond during the call", res.SentAt)
			}
			if got, want := readInput(t, path), clearedInput+tt.want; got != want {
				t.Errorf("got input %q, want %q", got, want)
			}
			if !strings.Contains(res.Response, "ready") {
				t.Errorf("got response %q, want the terminal content", res.Response)
			}
		})
	}
}

func TestExecutePrompt_LongPrompt(t *testing.T) {
	path := startRecorder(t, "receiver-long")
	listSessions(t, claudeUtils.LiveSession{PID: panePID(t, "receiver-long"), SessionID: testSessionID, Status: "busy"})
	prompt := strings.Repeat("0123456789", 5000)
	if _, err := NewService().ExecutePrompt(context.Background(), ExecutePromptRequest{SessionID: testSessionID, Prompt: prompt}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := readInput(t, path); got != clearedInput+"\x1b[200~"+prompt+"\x1b[201~\r" {
		t.Errorf("got %d bytes of input, want the whole prompt", len(got))
	}
}

func TestExecutePrompt_FindsSession(t *testing.T) {
	path := startRecorder(t, "receiver-one")
	otherPath := startRecorder(t, "receiver-two")
	listSessions(t,
		claudeUtils.LiveSession{SessionID: testSessionID},
		claudeUtils.LiveSession{PID: os.Getpid(), SessionID: testSessionID, Status: "idle"},
		claudeUtils.LiveSession{PID: panePID(t, "receiver-two"), SessionID: otherSessionID, Status: "idle"},
		claudeUtils.LiveSession{PID: panePID(t, "receiver-one"), SessionID: testSessionID, Status: "idle"},
	)
	if _, err := NewService().ExecutePrompt(context.Background(), ExecutePromptRequest{SessionID: testSessionID, Prompt: "hello"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := readInput(t, path), clearedInput+"\x1b[200~hello\x1b[201~\r"; got != want {
		t.Errorf("got input %q, want %q", got, want)
	}
	if got := readInput(t, otherPath); got != "" {
		t.Errorf("prompt reached another session: %q", got)
	}
}

func TestExecutePrompt_UnreachableSession(t *testing.T) {
	path := startRecorder(t, "receiver-test")
	pid := panePID(t, "receiver-test")
	tests := []struct {
		name     string
		sessions []claudeUtils.LiveSession
		want     error
	}{
		{"no sessions", nil, ErrSessionNotFound},
		{"partial id", []claudeUtils.LiveSession{{PID: pid, SessionID: testSessionID + "0", Status: "idle"}}, ErrSessionNotFound},
		{"process has exited", []claudeUtils.LiveSession{{SessionID: testSessionID}}, ErrSessionNotFound},
		{"outside tmux", []claudeUtils.LiveSession{{PID: os.Getpid(), SessionID: testSessionID, Status: "idle"}}, ErrSessionNotInTmux},
		{"permission prompt open", []claudeUtils.LiveSession{{PID: pid, SessionID: testSessionID, Status: "waiting", WaitingFor: "permission prompt"}}, ErrClaudeNotReady},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			listSessions(t, tt.sessions...)
			_, err := NewService().ExecutePrompt(context.Background(), ExecutePromptRequest{SessionID: testSessionID, Prompt: "hello"})
			if !errors.Is(err, tt.want) {
				t.Errorf("got error %v, want %v", err, tt.want)
			}
		})
	}
	if got := readInput(t, path); got != "" {
		t.Errorf("got input %q, want none", got)
	}
}

func TestExecutePrompt_RefusesPlainShell(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	startSession(t, "receiver-shell", "exec sh")
	listSessions(t, claudeUtils.LiveSession{PID: panePID(t, "receiver-shell"), SessionID: testSessionID, Status: "idle"})
	_, err := NewService().ExecutePrompt(context.Background(), ExecutePromptRequest{SessionID: testSessionID, Prompt: "touch " + marker})
	if !errors.Is(err, ErrClaudeNotRunning) {
		t.Errorf("got error %v, want %v", err, ErrClaudeNotRunning)
	}
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("the prompt ran as a shell command")
	}
}

func TestExecutePrompt_PermissionMode(t *testing.T) {
	cycle := []string{"manual mode on", "accept edits on", "plan mode on", "bypass permissions on", "auto mode on"}
	from := func(start int) []string { return append(append([]string{}, cycle[start:]...), cycle[:start]...) }
	const sent = "\x1b[200~hello\x1b[201~\r"

	tests := []struct {
		name        string
		modes       []string
		userDefault string
		projectMode string
		plan        bool
		bypass      bool
		want        string
		wantErr     error
	}{
		{"keeps bypass when it is the default", from(3), "bypassPermissions", "", false, false, sent, nil},
		{"returns to the default bypass", from(0), "bypassPermissions", "", false, false, strings.Repeat(shiftTab, 3) + sent, nil},
		{"returns to the default after a plan", from(2), "bypassPermissions", "", false, false, shiftTab + sent, nil},
		{"turns on plan mode with shift+tab", from(3), "bypassPermissions", "", true, false, strings.Repeat(shiftTab, 4) + sent, nil},
		{"stays in plan mode for another plan", from(2), "bypassPermissions", "", true, false, sent, nil},
		{"project settings win", from(3), "bypassPermissions", "acceptEdits", false, false, strings.Repeat(shiftTab, 3) + sent, nil},
		{"manual mode without settings", from(3), "", "", false, false, strings.Repeat(shiftTab, 2) + sent, nil},
		{"manual mode when the default is not available", []string{"plan mode on", "manual mode on", "accept edits on"}, "bypassPermissions", "", false, false, strings.Repeat(shiftTab, 3) + shiftTab + sent, nil},
		{"switches to bypass when asked", from(0), "", "", false, true, strings.Repeat(shiftTab, 3) + sent, nil},
		{"bypass unavailable restores the mode", []string{"manual mode on", "accept edits on", "plan mode on"}, "", "", false, true, strings.Repeat(shiftTab, 3), ErrBypassPermissionUnavailable},
		{"uses /plan when shift+tab has no plan mode", []string{"bypass permissions on", "auto mode on", "manual mode on", "accept edits on"}, "bypassPermissions", "", true, false, strings.Repeat(shiftTab, 4) + "/plan " + sent, nil},
		{"never sends without a visible input", []string{"Do you want to proceed?"}, "", "", false, false, "", ErrClaudeNotReady},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, directory := t.TempDir(), t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", config)
			writeDefaultMode(t, filepath.Join(config, "settings.json"), tt.userDefault)
			writeDefaultMode(t, filepath.Join(directory, ".claude", "settings.json"), tt.projectMode)
			path := startRecorder(t, "receiver-mode", tt.modes...)
			listSessions(t, claudeUtils.LiveSession{PID: panePID(t, "receiver-mode"), SessionID: testSessionID, Directory: directory, Status: "idle"})
			_, err := NewService().ExecutePrompt(context.Background(), ExecutePromptRequest{
				SessionID: testSessionID, Prompt: "hello", IsPlanMode: tt.plan, IsDangerouslyByPassPermission: tt.bypass,
			})
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("got error %v, want %v", err, tt.wantErr)
			}
			if got, want := readInput(t, path), clearedInput+tt.want; got != want {
				t.Errorf("got input %q, want %q", got, want)
			}
		})
	}
}

func writeDefaultMode(t *testing.T, path, mode string) {
	t.Helper()
	if mode == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create settings folder: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"permissions":{"defaultMode":"`+mode+`"}}`), 0o600); err != nil {
		t.Fatalf("write settings: %v", err)
	}
}
