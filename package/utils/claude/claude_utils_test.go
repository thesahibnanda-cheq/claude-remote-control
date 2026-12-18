package claudeUtils

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func installProgram(t *testing.T, path, wantArgs, output string, exitCode string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create program folder: %v", err)
	}
	if err := os.WriteFile(path+".output", []byte(output), 0o600); err != nil {
		t.Fatalf("write program output: %v", err)
	}
	script := "#!/bin/sh\n[ \"$*\" = '" + wantArgs + "' ] || exit 64\ncat '" + path + ".output'\nexit " + exitCode + "\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatalf("write program: %v", err)
	}
}

func installClaude(t *testing.T, output, exitCode string) {
	t.Helper()
	dir := t.TempDir()
	installProgram(t, filepath.Join(dir, "claude"), "agents --json", output, exitCode)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func installAIHooks(t *testing.T, output, exitCode string) {
	t.Helper()
	home := t.TempDir()
	installProgram(t, filepath.Join(home, "ai_hooks", "bin", "ai_hooks"), "-agent claude --oldSession --json", output, exitCode)
	t.Setenv("HOME", home)
}

func TestListLiveSessions(t *testing.T) {
	installClaude(t, `[
		{"pid":10,"cwd":"/work/a","kind":"interactive","startedAt":1797437485114,"sessionId":"one","name":"First","status":"waiting","waitingFor":"permission prompt"},
		{"cwd":"/work/b","kind":"background","startedAt":1797437485000,"id":"b","state":"working"}
	]`, "0")
	got, err := ListLiveSessions(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []LiveSession{
		{PID: 10, SessionID: "one", Name: "First", Directory: "/work/a", Kind: "interactive", Status: "waiting", WaitingFor: "permission prompt", StartedAtMillis: 1797437485114},
		{Directory: "/work/b", Kind: "background", StartedAtMillis: 1797437485000},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestListOldSessions(t *testing.T) {
	installAIHooks(t, `[{"id":"one","title":"First","cwd":"/work/a","ended_at":"2026-12-17T10:00:00+05:30"}]`, "0")
	got, err := ListOldSessions(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1", len(got))
	}
	if want := time.Date(2026, 12, 17, 4, 30, 0, 0, time.UTC); !got[0].EndedAt.Equal(want) {
		t.Errorf("got end time %v, want %v", got[0].EndedAt, want)
	}
	got[0].EndedAt = time.Time{}
	if want := (OldSession{SessionID: "one", Title: "First", Directory: "/work/a"}); got[0] != want {
		t.Errorf("got %+v, want %+v", got[0], want)
	}
}

func TestListSessions_Empty(t *testing.T) {
	installClaude(t, "[]", "0")
	installAIHooks(t, "[]\n", "0")
	if got, err := ListLiveSessions(context.Background()); err != nil || len(got) != 0 {
		t.Errorf("live: got %v, %v, want no sessions", got, err)
	}
	if got, err := ListOldSessions(context.Background()); err != nil || len(got) != 0 {
		t.Errorf("old: got %v, %v, want no sessions", got, err)
	}
}

func TestListSessions_Failures(t *testing.T) {
	tests := []struct {
		name     string
		output   string
		exitCode string
	}{
		{"command fails", "[]", "1"},
		{"invalid json", "not json", "0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			installClaude(t, tt.output, tt.exitCode)
			installAIHooks(t, tt.output, tt.exitCode)
			if got, err := ListLiveSessions(context.Background()); err == nil {
				t.Errorf("live: expected an error, got %v", got)
			}
			if got, err := ListOldSessions(context.Background()); err == nil {
				t.Errorf("old: expected an error, got %v", got)
			}
		})
	}

	t.Run("ai_hooks is missing", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		if got, err := ListOldSessions(context.Background()); err == nil {
			t.Errorf("expected an error, got %v", got)
		}
	})
}

func TestListOldSessionsPrefersAIHooksNextToProgram(t *testing.T) {
	installAIHooks(t, `[{"id":"from-home"}]`, "0")
	programDir := t.TempDir()
	installProgram(t, filepath.Join(programDir, "ai_hooks"), "-agent claude --oldSession --json", `[{"id":"from-program-folder"}]`, "0")
	original := _executable
	_executable = func() (string, error) { return filepath.Join(programDir, "claude-remote-control"), nil }
	t.Cleanup(func() { _executable = original })

	got, err := ListOldSessions(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].SessionID != "from-program-folder" {
		t.Errorf("got %+v, want the ai_hooks next to the program", got)
	}
}
