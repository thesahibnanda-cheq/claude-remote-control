package providerService

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
)

var baseTime = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

func hoursAfterBase(hours int) time.Time {
	return baseTime.Add(time.Duration(hours) * time.Hour)
}

func serviceWith(live []claudeUtils.LiveSession, liveErr error, old []claudeUtils.OldSession, oldErr error) Service {
	return &service{
		listLiveSessions: func(context.Context) ([]claudeUtils.LiveSession, error) { return live, liveErr },
		listOldSessions:  func(context.Context) ([]claudeUtils.OldSession, error) { return old, oldErr },
	}
}

func TestGetAllSessions(t *testing.T) {
	live := []claudeUtils.LiveSession{
		{PID: 1, SessionID: "live-early", Name: "Early", Directory: "/work/a", Status: "idle", StartedAtMillis: hoursAfterBase(1).UnixMilli()},
		{PID: 2, SessionID: "live-late", Directory: "/work/project", Status: "waiting", WaitingFor: "permission prompt", StartedAtMillis: hoursAfterBase(3).UnixMilli()},
		{PID: 3, SessionID: "live-early", Name: "Early", Directory: "/work/a", Status: "busy", StartedAtMillis: hoursAfterBase(2).UnixMilli()},
		{Directory: "/work/no-id", StartedAtMillis: hoursAfterBase(9).UnixMilli()},
	}
	old := []claudeUtils.OldSession{
		{SessionID: "old-early", Title: "Old early", Directory: "/work/b", EndedAt: hoursAfterBase(-5)},
		{SessionID: "live-late", Title: "Resumed", Directory: "/work/project", EndedAt: hoursAfterBase(-1)},
		{SessionID: "old-late", Directory: "/work/untitled", EndedAt: hoursAfterBase(-2)},
		{SessionID: "old-bare", EndedAt: hoursAfterBase(-9)},
	}

	got, err := serviceWith(live, nil, old, nil).GetAllSessions(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for i := range got.Sessions {
		if !got.Sessions[i].StartedAt.IsZero() {
			got.Sessions[i].StartedAt = got.Sessions[i].StartedAt.UTC()
		}
	}
	want := []Session{
		{SessionID: "live-late", Title: "Resumed", Directory: "/work/project", IsLive: true, Status: "waiting", WaitingFor: "permission prompt", StartedAt: hoursAfterBase(3)},
		{SessionID: "live-early", Title: "Early", Directory: "/work/a", IsLive: true, Status: "busy", StartedAt: hoursAfterBase(2)},
		{SessionID: "old-late", Title: "untitled", Directory: "/work/untitled", EndedAt: hoursAfterBase(-2)},
		{SessionID: "old-early", Title: "Old early", Directory: "/work/b", EndedAt: hoursAfterBase(-5)},
		{SessionID: "old-bare", EndedAt: hoursAfterBase(-9)},
	}
	if !reflect.DeepEqual(got.Sessions, want) {
		t.Errorf("got  %+v\nwant %+v", got.Sessions, want)
	}
}

func TestGetAllSessions_Empty(t *testing.T) {
	got, err := serviceWith(nil, nil, nil, nil).GetAllSessions(context.Background())
	if err != nil || len(got.Sessions) != 0 {
		t.Errorf("got %v, %v, want no sessions", got.Sessions, err)
	}
}

func TestGetAllSessions_SourceFails(t *testing.T) {
	failure := errors.New("source failed")
	live := []claudeUtils.LiveSession{{SessionID: "live"}}
	old := []claudeUtils.OldSession{{SessionID: "old"}}
	for name, service := range map[string]Service{
		"live": serviceWith(nil, failure, old, nil),
		"old":  serviceWith(live, nil, nil, failure),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := service.GetAllSessions(context.Background())
			if !errors.Is(err, failure) {
				t.Errorf("got error %v, want %v", err, failure)
			}
			if len(got.Sessions) != 0 {
				t.Errorf("got a partial list: %v", got.Sessions)
			}
		})
	}
}
