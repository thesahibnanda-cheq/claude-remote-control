package providerService

import (
	"context"
	"errors"
	"reflect"
	"testing"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
)

func TestGetChat(t *testing.T) {
	messages := []claudeUtils.ChatMessage{
		{Role: claudeUtils.RoleUser, Text: "question", SentAt: baseTime},
		{Role: claudeUtils.RoleClaude, Text: "answer", SentAt: hoursAfterBase(1)},
	}
	provider := &service{readChat: func(sessionID string) ([]claudeUtils.ChatMessage, error) {
		if sessionID != "id" {
			return nil, claudeUtils.ErrTranscriptNotFound
		}
		return messages, nil
	}}

	got, err := provider.GetChat(context.Background(), GetChatRequest{SessionID: "id"})
	if err != nil || !reflect.DeepEqual(got.Messages, messages) {
		t.Errorf("got %+v, %v, want %+v", got.Messages, err, messages)
	}
	if _, err := provider.GetChat(context.Background(), GetChatRequest{SessionID: "other"}); !errors.Is(err, claudeUtils.ErrTranscriptNotFound) {
		t.Errorf("unknown session: got error %v", err)
	}
	if _, err := provider.GetChat(context.Background(), GetChatRequest{}); !errors.Is(err, ErrSessionIDRequired) {
		t.Errorf("missing id: got error %v", err)
	}
}
