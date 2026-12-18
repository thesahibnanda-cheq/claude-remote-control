package receiverService

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"time"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
)

const (
	_backgroundKind = "background"
	_exitTimeout    = 15 * time.Second
	_exitPollDelay  = 200 * time.Millisecond
)

type TakeOverSessionRequest struct {
	SessionID          string
	IsInterruptAllowed bool
}

type OpenedSession struct {
	TmuxSession string
	SessionID   string
	IsOpen      bool
	IsOwned     bool
}

func (s *service) TakeOverSession(ctx context.Context, req TakeOverSessionRequest) (res OpenSessionResponse, err error) {
	if req.SessionID == "" {
		return res, ErrSessionIDRequired
	}
	s.openMu.Lock()
	defer s.openMu.Unlock()

	outside, err := listOutsideTmux(ctx, req.SessionID)
	if err != nil {
		return res, err
	}
	directory := ""
	for _, session := range outside {
		switch {
		case session.Kind == _backgroundKind:
			return res, ErrBackgroundSession
		case session.Status != _idleStatus && !req.IsInterruptAllowed:
			return res, ErrSessionBusy
		case !claudeUtils.HasTranscript(req.SessionID):
			return res, claudeUtils.ErrTranscriptNotFound
		}
		if err := checkDirectory(session.Directory); err != nil {
			return res, err
		}
		directory = session.Directory
	}
	for _, session := range outside {
		if err := closeProcess(ctx, session); err != nil {
			return res, err
		}
	}
	return s.openSession(ctx, OpenSessionRequest{SessionID: req.SessionID}, directory)
}

func listOutsideTmux(ctx context.Context, sessionID string) ([]claudeUtils.LiveSession, error) {
	live, err := claudeUtils.ListLiveSessions(ctx)
	if err != nil {
		return nil, err
	}
	var outside []claudeUtils.LiveSession
	for _, session := range live {
		if session.SessionID != sessionID || session.PID <= 1 {
			continue
		}
		_, err := findPaneOfProcess(ctx, session.PID)
		if errors.Is(err, ErrSessionNotInTmux) {
			outside = append(outside, session)
		} else if err != nil {
			return nil, err
		}
	}
	return outside, nil
}

func closeProcess(ctx context.Context, session claudeUtils.LiveSession) error {
	if err := syscall.Kill(session.PID, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("close the open session: %w", err)
	}
	for deadline := time.Now().Add(_exitTimeout); time.Now().Before(deadline); time.Sleep(_exitPollDelay) {
		if errors.Is(syscall.Kill(session.PID, 0), syscall.ESRCH) {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return ErrSessionDidNotClose
}

func (s *service) OpenedSessions(ctx context.Context) []OpenedSession {
	s.openedMu.Lock()
	defer s.openedMu.Unlock()
	owners, _ := listTmuxOwners(ctx)
	for i, session := range s.opened {
		s.opened[i].IsOpen = hasTmuxSession(ctx, session.TmuxSession)
		if owner := owners[session.TmuxSession]; owner != "" {
			s.opened[i].SessionID = owner
		}
	}
	return append([]OpenedSession(nil), s.opened...)
}

func (s *service) CloseOpenedSessions(ctx context.Context) error {
	var failures []error
	for _, session := range s.OpenedSessions(ctx) {
		if !session.IsOpen || !session.IsOwned {
			continue
		}
		if _, err := runTmux(ctx, "", "kill-session", "-t", "="+session.TmuxSession); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *service) rememberOpened(tmuxSession, sessionID string, isOwned bool) {
	s.openedMu.Lock()
	defer s.openedMu.Unlock()
	for i, session := range s.opened {
		if session.TmuxSession == tmuxSession {
			s.opened[i].SessionID = sessionID
			return
		}
	}
	s.opened = append(s.opened, OpenedSession{TmuxSession: tmuxSession, SessionID: sessionID, IsOpen: true, IsOwned: isOwned})
}

func hasTmuxSession(ctx context.Context, name string) bool {
	_, err := runTmux(ctx, "", "has-session", "-t", "="+name)
	return err == nil
}

func listTmuxOwners(ctx context.Context) (map[string]string, error) {
	live, err := claudeUtils.ListLiveSessions(ctx)
	if err != nil {
		return nil, err
	}
	owners := make(map[string]string)
	for _, session := range live {
		if session.PID <= 1 {
			continue
		}
		pane, err := findPaneOfProcess(ctx, session.PID)
		if err != nil {
			continue
		}
		if name, err := runTmux(ctx, "", "display-message", "-p", "-t", pane, "#{session_name}"); err == nil {
			owners[strings.TrimSpace(name)] = session.SessionID
		}
	}
	return owners, nil
}
