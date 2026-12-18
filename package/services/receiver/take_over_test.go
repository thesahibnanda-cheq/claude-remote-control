package receiverService

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

func writeSavedChat(t *testing.T, sessionID string) {
	t.Helper()
	config := t.TempDir()
	path := filepath.Join(config, "projects", "p", sessionID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create project folder: %v", err)
	}
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("write chat: %v", err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", config)
}

func startOutsideTmux(t *testing.T) (*exec.Cmd, chan struct{}) {
	t.Helper()
	process := exec.Command("sleep", "60")
	if err := process.Start(); err != nil {
		t.Fatalf("start process: %v", err)
	}
	exited := make(chan struct{})
	go func() {
		_ = process.Wait()
		close(exited)
	}()
	t.Cleanup(func() { _ = process.Process.Kill() })
	return process, exited
}

func isRunning(exited chan struct{}) bool {
	select {
	case <-exited:
		return false
	case <-time.After(300 * time.Millisecond):
		return true
	}
}

func installWithOutsideProcess(t *testing.T, session claudeUtils.LiveSession) (fakeInstall, chan struct{}) {
	t.Helper()
	process, exited := startOutsideTmux(t)
	session.PID, session.SessionID = process.Process.Pid, testSessionID
	install := installResumableClaude(t, "manual mode on", "", []claudeUtils.LiveSession{session})
	listingPath := filepath.Join(filepath.Dir(install.callsPath), "listing")
	go func() {
		<-exited
		_ = os.WriteFile(listingPath, []byte("[]"), 0o600)
	}()
	return install, exited
}

func TestTakeOverSession_MovesIdleSessionIntoTmux(t *testing.T) {
	directory := realDirectory(t)
	writeSavedChat(t, testSessionID)
	install, exited := installWithOutsideProcess(t, claudeUtils.LiveSession{Kind: "interactive", Status: "idle", Directory: directory})
	service := NewService()

	got, err := service.TakeOverSession(context.Background(), TakeOverSessionRequest{SessionID: testSessionID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if isRunning(exited) {
		t.Error("the session is still open in the other terminal")
	}
	if got.TmuxSession != "claude-"+testSessionID || got.IsAlreadyOpen {
		t.Errorf("got %+v, want a newly opened tmux session", got)
	}
	if calls, want := readCalls(t, install), directory+" --resume "+testSessionID+"\n"; calls != want {
		t.Errorf("got claude calls %q, want %q", calls, want)
	}

	want := []OpenedSession{{TmuxSession: got.TmuxSession, SessionID: testSessionID, IsOpen: true, IsOwned: true}}
	if opened := service.OpenedSessions(context.Background()); !reflect.DeepEqual(opened, want) {
		t.Errorf("got opened sessions %+v, want %+v", opened, want)
	}
	if err := service.CloseOpenedSessions(context.Background()); err != nil {
		t.Fatalf("close sessions: %v", err)
	}
	want[0].IsOpen = false
	if opened := service.OpenedSessions(context.Background()); !reflect.DeepEqual(opened, want) {
		t.Errorf("after closing: got %+v, want %+v", opened, want)
	}
}

func TestTakeOverSession_BusySessionNeedsConfirmation(t *testing.T) {
	for _, status := range []string{"busy", "waiting"} {
		t.Run(status, func(t *testing.T) {
			writeSavedChat(t, testSessionID)
			_, exited := installWithOutsideProcess(t, claudeUtils.LiveSession{Kind: "interactive", Status: status, Directory: realDirectory(t)})
			if _, err := NewService().TakeOverSession(context.Background(), TakeOverSessionRequest{SessionID: testSessionID}); !errors.Is(err, ErrSessionBusy) {
				t.Fatalf("got error %v, want %v", err, ErrSessionBusy)
			}
			if !isRunning(exited) {
				t.Fatal("the busy session was closed without confirmation")
			}
			if _, err := NewService().TakeOverSession(context.Background(), TakeOverSessionRequest{SessionID: testSessionID, IsInterruptAllowed: true}); err != nil {
				t.Errorf("confirmed: unexpected error: %v", err)
			}
		})
	}
}

func TestTakeOverSession_NeverClosesWhatItCannotReopen(t *testing.T) {
	tests := []struct {
		name    string
		session claudeUtils.LiveSession
		saved   bool
		want    error
	}{
		{"background session", claudeUtils.LiveSession{Kind: "background", Status: "idle", Directory: "/"}, true, ErrBackgroundSession},
		{"nothing saved", claudeUtils.LiveSession{Kind: "interactive", Status: "idle", Directory: "/"}, false, claudeUtils.ErrTranscriptNotFound},
		{"folder is gone", claudeUtils.LiveSession{Kind: "interactive", Status: "idle", Directory: "/definitely/not/here"}, true, ErrDirectoryNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeSavedChat(t, otherSessionID)
			if tt.saved {
				writeSavedChat(t, testSessionID)
			}
			install, exited := installWithOutsideProcess(t, tt.session)
			_, err := NewService().TakeOverSession(context.Background(), TakeOverSessionRequest{SessionID: testSessionID, IsInterruptAllowed: true})
			if !errors.Is(err, tt.want) {
				t.Errorf("got error %v, want %v", err, tt.want)
			}
			if !isRunning(exited) {
				t.Error("the session was closed")
			}
			if calls := readCalls(t, install); calls != "" {
				t.Errorf("claude was started: %q", calls)
			}
		})
	}
}

func TestTakeOverSession_OpensOldSession(t *testing.T) {
	directory := realDirectory(t)
	install := installResumableClaude(t, "manual mode on", "", nil, claudeUtils.OldSession{SessionID: testSessionID, Directory: directory})
	if _, err := NewService().TakeOverSession(context.Background(), TakeOverSessionRequest{SessionID: testSessionID}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calls, want := readCalls(t, install), directory+" --resume "+testSessionID+"\n"; calls != want {
		t.Errorf("got claude calls %q, want %q", calls, want)
	}
}

func TestOpenSession_UsesAnotherNameWhenTaken(t *testing.T) {
	directory := realDirectory(t)
	install := installResumableClaude(t, "manual mode on", "", nil, claudeUtils.OldSession{SessionID: testSessionID, Directory: directory})
	service := NewService()
	first, err := service.OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID})
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	listing, err := jsonUtils.FromObjectToString([]claudeUtils.LiveSession{{PID: panePID(t, first.TmuxSession), SessionID: otherSessionID, Status: "idle"}})
	if err != nil {
		t.Fatalf("build listing: %v", err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(install.callsPath), "listing"), []byte(listing), 0o600); err != nil {
		t.Fatalf("write listing: %v", err)
	}
	if opened := service.OpenedSessions(context.Background()); len(opened) != 1 || opened[0].SessionID != otherSessionID {
		t.Errorf("got opened sessions %+v, want the current id after /clear", opened)
	}

	second, err := service.OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID})
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	t.Cleanup(func() { _ = exec.Command("tmux", "kill-session", "-t", "="+second.TmuxSession).Run() })
	if want := first.TmuxSession + "-2"; second.TmuxSession != want {
		t.Errorf("got tmux session %q, want %q", second.TmuxSession, want)
	}
	if calls := strings.Count(readCalls(t, install), "\n"); calls != 2 {
		t.Errorf("claude was started %d times, want twice", calls)
	}
}
