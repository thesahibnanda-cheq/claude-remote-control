package providerService

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
)

func TestGetReply(t *testing.T) {
	long := time.Now().Add(-time.Minute)
	answered := claudeUtils.Turn{Prompt: "question", PromptedAt: baseTime, Messages: []string{"Checking.", "Looking.", "answer"}, LastEntryAt: long}
	silent := claudeUtils.Turn{Prompt: "question", PromptedAt: baseTime, IsMidStep: true, LastEntryAt: long}
	midStep := func(last time.Time) claudeUtils.Turn {
		return claudeUtils.Turn{Prompt: "question", PromptedAt: baseTime, Messages: []string{"Checking."}, IsMidStep: true, LastEntryAt: last}
	}
	process := func(status, waitingFor string) claudeUtils.LiveSession {
		return claudeUtils.LiveSession{PID: 1, SessionID: "id", Status: status, WaitingFor: waitingFor}
	}
	full := GetReplyResponse{Prompt: "question", PromptedAt: baseTime, Reply: "answer", Updates: []string{"Checking.", "Looking."}}
	with := func(res GetReplyResponse, status, waitingFor string, finished bool) GetReplyResponse {
		res.Status, res.WaitingFor, res.IsFinished = status, waitingFor, finished
		return res
	}
	partial := GetReplyResponse{Prompt: "question", PromptedAt: baseTime, Reply: "Checking.", Updates: []string{}}

	tests := []struct {
		name      string
		live      []claudeUtils.LiveSession
		turn      claudeUtils.Turn
		turnErr   error
		sentAfter time.Time
		want      GetReplyResponse
	}{
		{"finished", []claudeUtils.LiveSession{process("idle", "")}, answered, nil, baseTime, with(full, "idle", "", true)},
		{"still working", []claudeUtils.LiveSession{process("busy", "")}, answered, nil, time.Time{}, with(full, "busy", "", false)},
		{"waiting for permission", []claudeUtils.LiveSession{process("waiting", "permission prompt")}, midStep(long), nil, time.Time{}, with(partial, "waiting", "permission prompt", false)},
		{"old session", []claudeUtils.LiveSession{{PID: 2, SessionID: "other", Status: "busy"}}, answered, nil, time.Time{}, with(full, "", "", true)},
		{"busy in a second terminal", []claudeUtils.LiveSession{process("busy", ""), process("idle", "")}, answered, nil, time.Time{}, with(full, "busy", "", false)},
		{"answer not written yet", []claudeUtils.LiveSession{process("idle", "")}, midStep(time.Now()), nil, time.Time{}, with(partial, "idle", "", false)},
		{"interrupted", []claudeUtils.LiveSession{process("idle", "")}, silent, nil, time.Time{}, GetReplyResponse{Prompt: "question", PromptedAt: baseTime, Status: "idle", IsFinished: true}},
		{"previous answer is not returned for a new prompt", []claudeUtils.LiveSession{process("idle", "")}, answered, nil, baseTime.Add(time.Millisecond), GetReplyResponse{Status: "idle"}},
		{"first prompt not written yet", []claudeUtils.LiveSession{process("idle", "")}, claudeUtils.Turn{}, claudeUtils.ErrTranscriptNotFound, baseTime, GetReplyResponse{Status: "idle"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := &service{
				listLiveSessions: func(context.Context) ([]claudeUtils.LiveSession, error) { return tt.live, nil },
				readLatestTurn:   func(string) (claudeUtils.Turn, error) { return tt.turn, tt.turnErr },
			}
			got, err := provider.GetReply(context.Background(), GetReplyRequest{SessionID: "id", SentAfter: tt.sentAfter})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestGetReply_Failures(t *testing.T) {
	failure := errors.New("listing failed")
	tests := []struct {
		name      string
		sessionID string
		listErr   error
		want      error
	}{
		{"missing id", "", nil, ErrSessionIDRequired},
		{"listing fails", "id", failure, failure},
		{"unknown session", "id", nil, claudeUtils.ErrTranscriptNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider := &service{
				listLiveSessions: func(context.Context) ([]claudeUtils.LiveSession, error) { return nil, tt.listErr },
				readLatestTurn:   func(string) (claudeUtils.Turn, error) { return claudeUtils.Turn{}, claudeUtils.ErrTranscriptNotFound },
			}
			if _, err := provider.GetReply(context.Background(), GetReplyRequest{SessionID: tt.sessionID}); !errors.Is(err, tt.want) {
				t.Errorf("got error %v, want %v", err, tt.want)
			}
		})
	}
}
