package claudeOldSessions

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"time"

	claudeSessionStore "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude/sessionstore"
)

type Session struct {
	ID             string
	Title          string
	CWD            string
	TranscriptPath string
	Time           time.Time
}

func Load(ctx context.Context, claudeDir string) ([]Session, error) {
	exits, err := claudeSessionStore.New(claudeDir).Exits(ctx)
	if err != nil {
		return nil, err
	}

	sessions := make([]Session, 0, len(exits))
	for id, e := range exits {
		transcript := findTranscript(claudeDir, id)
		if transcript == "" {
			continue
		}
		at, _ := time.Parse(time.RFC3339, e.Time)
		title := e.Title
		if title == "" {
			title = claudeSessionStore.TranscriptTitle(transcript)
		}
		cwd := e.CWD
		if cwd == "" {
			cwd = claudeSessionStore.TranscriptCWD(transcript)
		}
		sessions = append(sessions, Session{ID: id, Title: title, CWD: cwd, TranscriptPath: transcript, Time: at})
	}

	sort.SliceStable(sessions, func(i, j int) bool {
		if !sessions[i].Time.Equal(sessions[j].Time) {
			return sessions[i].Time.After(sessions[j].Time)
		}
		return sessions[i].ID < sessions[j].ID
	})
	return sessions, nil
}

func findTranscript(claudeDir, sessionID string) string {
	if sessionID == "" || strings.ContainsAny(sessionID, `/\*?[]`) || strings.Contains(sessionID, "..") {
		return ""
	}
	matches, err := filepath.Glob(filepath.Join(claudeDir, "projects", "*", sessionID+".jsonl"))
	if err != nil || len(matches) == 0 {
		return ""
	}
	return matches[0]
}
