package providerService

import (
	"context"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
)

type GetChatRequest struct {
	SessionID string
}

type GetChatResponse struct {
	Messages []claudeUtils.ChatMessage
}

func (s *service) GetChat(_ context.Context, req GetChatRequest) (res GetChatResponse, err error) {
	if req.SessionID == "" {
		return res, ErrSessionIDRequired
	}
	res.Messages, err = s.readChat(req.SessionID)
	return res, err
}
