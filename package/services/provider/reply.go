package providerService

import (
	"context"
	"errors"
	"time"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
)

const (
	_idleStatus = "idle"
	_writeDelay = 3 * time.Second
)

var ErrSessionIDRequired = errors.New("session id is required")

type GetReplyRequest struct {
	SessionID string
	SentAfter time.Time
}

type GetReplyResponse struct {
	Prompt     string
	PromptedAt time.Time
	Reply      string
	Updates    []string
	IsFinished bool
	Status     string
	WaitingFor string
}

func (s *service) GetReply(ctx context.Context, req GetReplyRequest) (res GetReplyResponse, err error) {
	if req.SessionID == "" {
		return res, ErrSessionIDRequired
	}
	live, err := s.listLiveSessions(ctx)
	if err != nil {
		return res, err
	}
	for _, session := range live {
		if session.SessionID == req.SessionID && (res.Status == "" || res.Status == _idleStatus) {
			res.Status, res.WaitingFor = session.Status, session.WaitingFor
		}
	}

	turn, err := s.readLatestTurn(req.SessionID)
	if errors.Is(err, claudeUtils.ErrTranscriptNotFound) && res.Status != "" {
		return res, nil
	}
	if err != nil {
		return res, err
	}
	if turn.PromptedAt.Before(req.SentAfter) {
		return res, nil
	}

	res.Prompt, res.PromptedAt = turn.Prompt, turn.PromptedAt
	if last := len(turn.Messages) - 1; last >= 0 {
		res.Reply, res.Updates = turn.Messages[last], turn.Messages[:last]
	}
	isWritten := !turn.IsMidStep || time.Since(turn.LastEntryAt) > _writeDelay
	res.IsFinished = res.Status == "" || (res.Status == _idleStatus && isWritten)
	return res, nil
}
