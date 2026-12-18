package claudeOnExitHook

import (
	"os"
	"path/filepath"
	"testing"
)

func savedTranscript(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "chat.jsonl")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	return path
}

func readNote(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read note: %v", err)
	}
	return string(content)
}

func TestWriteExitNote_WritesSessionID(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note")
	if err := os.WriteFile(note, nil, 0o600); err != nil {
		t.Fatalf("create note: %v", err)
	}
	if err := WriteExitNote(note, "session-1", savedTranscript(t)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := readNote(t, note); got != "session-1\n" {
		t.Errorf("got %q, want %q", got, "session-1\n")
	}
	info, err := os.Stat(note)
	if err != nil {
		t.Fatalf("stat note: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("got mode %o, want 600", mode)
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(note), "*"))
	if len(leftovers) != 1 {
		t.Errorf("got files %q, want only the note", leftovers)
	}
}

func TestWriteExitNote_LastSessionWins(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note")
	transcript := savedTranscript(t)
	for _, sessionID := range []string{"before-clear", "after-clear"} {
		if err := WriteExitNote(note, sessionID, transcript); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if got := readNote(t, note); got != "after-clear\n" {
		t.Errorf("got %q, want %q", got, "after-clear\n")
	}
}

func TestWriteExitNote_Skips(t *testing.T) {
	tests := []struct {
		name       string
		notePath   string
		sessionID  string
		transcript func(t *testing.T) string
	}{
		{"no note file asked for", "", "session-1", savedTranscript},
		{"session id with a line break", "note", "session-1\nrm -rf", savedTranscript},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			folder := t.TempDir()
			note := tt.notePath
			if note != "" {
				note = filepath.Join(folder, note)
			}
			if err := WriteExitNote(note, tt.sessionID, tt.transcript(t)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if files, _ := filepath.Glob(filepath.Join(folder, "*")); len(files) != 0 {
				t.Errorf("got files %q, want none", files)
			}
		})
	}
}

func TestWriteExitNote_ClearsWhenChatNotSaved(t *testing.T) {
	tests := map[string]func(t *testing.T) string{
		"transcript missing": func(t *testing.T) string { return filepath.Join(t.TempDir(), "missing.jsonl") },
		"no transcript path": func(*testing.T) string { return "" },
	}
	for name, transcript := range tests {
		t.Run(name, func(t *testing.T) {
			note := filepath.Join(t.TempDir(), "note")
			if err := WriteExitNote(note, "started-by-claude", savedTranscript(t)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if err := WriteExitNote(note, "after-clear", transcript(t)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := readNote(t, note); got != "" {
				t.Errorf("got %q, want an empty note", got)
			}
		})
	}
}

func TestWriteExitNote_MissingFolder(t *testing.T) {
	note := filepath.Join(t.TempDir(), "gone", "note")
	if err := WriteExitNote(note, "session-1", savedTranscript(t)); err == nil {
		t.Error("got no error, want one")
	}
}
