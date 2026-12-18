package receiverService

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

type fakeInstall struct {
	inputPath string
	callsPath string
}

func installResumableClaude(t *testing.T, mode, onResume string, live []claudeUtils.LiveSession, old ...claudeUtils.OldSession) fakeInstall {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("find test binary: %v", err)
	}
	liveListing, err := jsonUtils.FromObjectToString(live)
	if err != nil {
		t.Fatalf("build live listing: %v", err)
	}
	oldListing, err := jsonUtils.FromObjectToString(old)
	if err != nil {
		t.Fatalf("build old listing: %v", err)
	}

	home := t.TempDir()
	listingPath := filepath.Join(home, "listing")
	install := fakeInstall{inputPath: filepath.Join(home, "input"), callsPath: filepath.Join(home, "calls")}
	claude := fmt.Sprintf(`#!/bin/sh
if [ "$*" = 'agents --json' ]; then cat '%[1]s'; exit; fi
echo "$PWD $*" >> '%[2]s'
%[3]s
printf '[{"pid":%%s,"sessionId":"%%s","status":"idle"}]' "$$" "$2" > '%[1]s'
stty raw -echo
FAKE_CLAUDE_MODES='%[4]s' FAKE_CLAUDE_INPUT='%[5]s' exec '%[6]s'
`, listingPath, install.callsPath, onResume, mode, install.inputPath, executable)
	files := map[string]string{
		listingPath: liveListing,
		filepath.Join(home, "claude-bin", "claude"):        claude,
		filepath.Join(home, "ai_hooks", "bin", "old"):      oldListing,
		filepath.Join(home, "ai_hooks", "bin", "ai_hooks"): "#!/bin/sh\ncat '" + filepath.Join(home, "ai_hooks", "bin", "old") + "'\n",
	}
	for path, content := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatalf("create folder: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatalf("write file: %v", err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", filepath.Join(home, "claude-bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Cleanup(func() { _ = exec.Command("tmux", "kill-session", "-t", "=claude-"+testSessionID).Run() })
	return install
}

func realDirectory(t *testing.T) string {
	t.Helper()
	directory, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve folder: %v", err)
	}
	return directory
}

func readCalls(t *testing.T, install fakeInstall) string {
	t.Helper()
	data, err := os.ReadFile(install.callsPath)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read calls: %v", err)
	}
	return string(data)
}

func TestOpenSession_OpensOldSessionReadyForPrompts(t *testing.T) {
	directory := realDirectory(t)
	install := installResumableClaude(t, "manual mode on", "", nil,
		claudeUtils.OldSession{SessionID: otherSessionID, Directory: "/"},
		claudeUtils.OldSession{SessionID: testSessionID, Directory: directory},
	)
	service := NewService()

	got, err := service.OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.TmuxSession != "claude-"+testSessionID || got.IsAlreadyOpen || !strings.Contains(got.Response, "manual mode on") {
		t.Errorf("got %+v, want a newly opened session showing its screen", got)
	}

	again, err := service.OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID})
	if err != nil {
		t.Fatalf("second open: unexpected error: %v", err)
	}
	if again.TmuxSession != got.TmuxSession || !again.IsAlreadyOpen {
		t.Errorf("second open: got %+v, want the same session marked as already open", again)
	}
	if calls, want := readCalls(t, install), directory+" --resume "+testSessionID+"\n"; calls != want {
		t.Errorf("got claude calls %q, want %q", calls, want)
	}

	if _, err := service.ExecutePrompt(context.Background(), ExecutePromptRequest{SessionID: testSessionID, Prompt: "hello"}); err != nil {
		t.Fatalf("send prompt: %v", err)
	}
	if input, want := readInput(t, install.inputPath), clearedInput+"\x1b[200~hello\x1b[201~\r"; input != want {
		t.Errorf("got input %q, want %q", input, want)
	}
}

func TestOpenSession_AllowsBypassOnlyWhenRequested(t *testing.T) {
	directory := realDirectory(t)
	install := installResumableClaude(t, "manual mode on", "", nil, claudeUtils.OldSession{SessionID: testSessionID, Directory: directory})
	if _, err := NewService().OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID, AllowDangerouslyByPassPermission: true}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls, want := readCalls(t, install), directory+" --resume "+testSessionID+" --allow-dangerously-skip-permissions\n"; calls != want {
		t.Errorf("got claude calls %q, want %q", calls, want)
	}
}

func TestOpenSession_NeverOpensTwice(t *testing.T) {
	t.Run("open in a normal terminal", func(t *testing.T) {
		install := installResumableClaude(t, "manual mode on", "",
			[]claudeUtils.LiveSession{{PID: os.Getpid(), SessionID: testSessionID, Status: "idle"}},
			claudeUtils.OldSession{SessionID: testSessionID, Directory: realDirectory(t)},
		)
		_, err := NewService().OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID})
		if !errors.Is(err, ErrSessionNotInTmux) {
			t.Errorf("got error %v, want %v", err, ErrSessionNotInTmux)
		}
		if calls := readCalls(t, install); calls != "" {
			t.Errorf("claude was started: %q", calls)
		}
	})

	t.Run("open in tmux and waiting for permission", func(t *testing.T) {
		startRecorder(t, "receiver-open")
		install := installResumableClaude(t, "manual mode on", "",
			[]claudeUtils.LiveSession{{PID: panePID(t, "receiver-open"), SessionID: testSessionID, Status: "waiting", WaitingFor: "permission prompt"}})
		got, err := NewService().OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.TmuxSession != "receiver-open" || !got.IsAlreadyOpen {
			t.Errorf("got %+v, want the existing tmux session", got)
		}
		service := NewService()
		if _, err := service.OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if err := service.CloseOpenedSessions(context.Background()); err != nil {
			t.Fatalf("close sessions: %v", err)
		}
		if opened := service.OpenedSessions(context.Background()); len(opened) != 1 || !opened[0].IsOpen || opened[0].IsOwned {
			t.Errorf("got %+v, want the existing tmux session left open", opened)
		}
		if calls := readCalls(t, install); calls != "" {
			t.Errorf("claude was started: %q", calls)
		}
	})
}

func TestOpenSession_RejectsInvalidRequests(t *testing.T) {
	install := installResumableClaude(t, "manual mode on", "", nil,
		claudeUtils.OldSession{SessionID: testSessionID, Directory: "/definitely/not/here"},
		claudeUtils.OldSession{SessionID: otherSessionID},
	)
	tests := []struct {
		name      string
		sessionID string
		want      error
	}{
		{"missing id", "", ErrSessionIDRequired},
		{"unknown id", "unknown", ErrOldSessionNotFound},
		{"folder was deleted", testSessionID, ErrDirectoryNotFound},
		{"folder is unknown", otherSessionID, ErrDirectoryNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewService().OpenSession(context.Background(), OpenSessionRequest{SessionID: tt.sessionID}); !errors.Is(err, tt.want) {
				t.Errorf("got error %v, want %v", err, tt.want)
			}
		})
	}
	if calls := readCalls(t, install); calls != "" {
		t.Errorf("claude was started: %q", calls)
	}
}

func TestOpenSession_ClaudeClosesAtOnce(t *testing.T) {
	installResumableClaude(t, "manual mode on", "exit 1", nil, claudeUtils.OldSession{SessionID: testSessionID, Directory: realDirectory(t)})
	if _, err := NewService().OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID}); !errors.Is(err, ErrClaudeNotRunning) {
		t.Errorf("got error %v, want %v", err, ErrClaudeNotRunning)
	}
}

func TestOpenSession_ReportsDialogAndKeepsItOpen(t *testing.T) {
	install := installResumableClaude(t, "Resume this conversation?", "", nil, claudeUtils.OldSession{SessionID: testSessionID, Directory: realDirectory(t)})
	opener := &service{openTimeout: 2 * time.Second}
	got, err := opener.OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID})
	if !errors.Is(err, ErrClaudeNotReady) {
		t.Errorf("got error %v, want %v", err, ErrClaudeNotReady)
	}
	if got.TmuxSession != "claude-"+testSessionID || !strings.Contains(got.Response, "Resume this conversation?") {
		t.Errorf("got %+v, want the open session and the dialog on its screen", got)
	}
	if input := readInput(t, install.inputPath); input != "" {
		t.Errorf("the dialog received input %q", input)
	}
	if output, err := exec.Command("tmux", "has-session", "-t", "=claude-"+testSessionID).CombinedOutput(); err != nil {
		t.Errorf("session was closed: %v: %s", err, output)
	}
}

func TestOpenSession_ContinuesWaitingForUnlistedSession(t *testing.T) {
	install := installResumableClaude(t, "manual mode on", "sleep 2", nil, claudeUtils.OldSession{SessionID: testSessionID, Directory: realDirectory(t)})
	impatient := &service{openTimeout: 100 * time.Millisecond}
	if _, err := impatient.OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID}); !errors.Is(err, ErrClaudeNotReady) {
		t.Fatalf("got error %v, want %v", err, ErrClaudeNotReady)
	}
	if _, err := NewService().OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID}); err != nil {
		t.Errorf("second open: unexpected error: %v", err)
	}
	if calls := strings.Count(readCalls(t, install), "\n"); calls != 1 {
		t.Errorf("claude was started %d times, want once", calls)
	}
}
