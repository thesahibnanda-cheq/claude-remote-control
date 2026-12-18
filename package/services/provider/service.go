package providerService

import (
	"context"
	"path/filepath"
	"sort"
	"time"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
)

type Service interface {
	GetAllSessions(ctx context.Context) (GetAllSessionsResponse, error)
	GetReply(ctx context.Context, req GetReplyRequest) (GetReplyResponse, error)
	GetChat(ctx context.Context, req GetChatRequest) (GetChatResponse, error)
}

type service struct {
	listLiveSessions func(ctx context.Context) ([]claudeUtils.LiveSession, error)
	listOldSessions  func(ctx context.Context) ([]claudeUtils.OldSession, error)
	readLatestTurn   func(sessionID string) (claudeUtils.Turn, error)
	readChat         func(sessionID string) ([]claudeUtils.ChatMessage, error)
}

func NewService() Service {
	return &service{
		listLiveSessions: claudeUtils.ListLiveSessions,
		listOldSessions:  claudeUtils.ListOldSessions,
		readLatestTurn:   claudeUtils.ReadLatestTurn,
		readChat:         claudeUtils.ReadChat,
	}
}

type GetAllSessionsResponse struct {
	Sessions []Session
}

type Session struct {
	SessionID  string
	Title      string
	Directory  string
	IsLive     bool
	Status     string
	WaitingFor string
	StartedAt  time.Time
	EndedAt    time.Time
}

func (s *service) GetAllSessions(ctx context.Context) (res GetAllSessionsResponse, err error) {
	live, err := s.listLiveSessions(ctx)
	if err != nil {
		return res, err
	}
	old, err := s.listOldSessions(ctx)
	if err != nil {
		return res, err
	}

	oldTitles := make(map[string]string, len(old))
	for _, session := range old {
		oldTitles[session.SessionID] = session.Title
	}

	sort.SliceStable(live, func(i, j int) bool { return live[i].StartedAtMillis > live[j].StartedAtMillis })
	sort.SliceStable(old, func(i, j int) bool { return old[i].EndedAt.After(old[j].EndedAt) })

	added := make(map[string]bool, len(live)+len(old))
	add := func(session Session) {
		if session.SessionID == "" || added[session.SessionID] {
			return
		}
		added[session.SessionID] = true
		res.Sessions = append(res.Sessions, session)
	}
	for _, session := range live {
		add(Session{
			SessionID:  session.SessionID,
			Title:      firstTitle(session.Directory, session.Name, oldTitles[session.SessionID]),
			Directory:  session.Directory,
			IsLive:     true,
			Status:     session.Status,
			WaitingFor: session.WaitingFor,
			StartedAt:  time.UnixMilli(session.StartedAtMillis),
		})
	}
	for _, session := range old {
		add(Session{
			SessionID: session.SessionID,
			Title:     firstTitle(session.Directory, session.Title),
			Directory: session.Directory,
			EndedAt:   session.EndedAt,
		})
	}
	return res, nil
}

func firstTitle(directory string, titles ...string) string {
	for _, title := range titles {
		if title != "" {
			return title
		}
	}
	if directory == "" {
		return ""
	}
	return filepath.Base(directory)
}
