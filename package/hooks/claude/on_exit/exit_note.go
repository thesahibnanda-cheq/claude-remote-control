package claudeOnExitHook

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

const ExitNoteFileVariable = "CLAUDE_EXIT_NOTE_FILE"

var safeSessionID = regexp.MustCompile(`^[0-9A-Za-z_-]+$`)

func WriteExitNote(notePath, sessionID, transcriptPath string) (err error) {
	if notePath == "" || !safeSessionID.MatchString(sessionID) {
		return nil
	}
	content := sessionID + "\n"
	if !isSaved(transcriptPath) {
		content = ""
	}

	pending, err := os.CreateTemp(filepath.Dir(notePath), ".exit-note-*")
	if err != nil {
		return fmt.Errorf("write exit note: %w", err)
	}
	defer func() {
		if err != nil {
			_ = os.Remove(pending.Name())
		}
	}()
	if _, err = pending.WriteString(content); err != nil {
		_ = pending.Close()
		return fmt.Errorf("write exit note: %w", err)
	}
	if err = pending.Close(); err != nil {
		return fmt.Errorf("write exit note: %w", err)
	}
	if err = os.Rename(pending.Name(), notePath); err != nil {
		return fmt.Errorf("write exit note: %w", err)
	}
	return nil
}

func isSaved(transcriptPath string) bool {
	if transcriptPath == "" {
		return false
	}
	_, err := os.Stat(transcriptPath)
	return !errors.Is(err, os.ErrNotExist)
}
