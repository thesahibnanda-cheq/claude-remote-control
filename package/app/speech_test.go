package remoteApp

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	transcribeService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/transcribe"
)

type fakeTranscriber struct{}

func (fakeTranscriber) Transcribe(context.Context, transcribeService.TranscribeRequest) (transcribeService.TranscribeResponse, error) {
	return transcribeService.TranscribeResponse{Text: "hello"}, nil
}

type phone struct {
	t      *testing.T
	base   string
	cookie string
}

func loginPhone(t *testing.T, h *harness) *phone {
	t.Helper()
	base := "http://127.0.0.1:" + portText(h.app.Port)
	key := h.clipboard[strings.Index(h.clipboard, "#key=")+len("#key="):]
	request, _ := http.NewRequest(http.MethodPost, base+"/api/login", strings.NewReader(`{"key":"`+key+`"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", base)
	response, err := http.DefaultClient.Do(request)
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("login: %v %v", response, err)
	}
	defer response.Body.Close()
	cookie, _, _ := strings.Cut(response.Header.Get("Set-Cookie"), ";")
	return &phone{t: t, base: base, cookie: cookie}
}

func (p *phone) features() string {
	p.t.Helper()
	request, _ := http.NewRequest(http.MethodGet, p.base+"/api/features", nil)
	request.Header.Set("Cookie", p.cookie)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		p.t.Fatalf("features: %v", err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return string(body)
}

func (p *phone) waitForFeatures(want string) {
	p.t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if p.features() == want {
			return
		}
	}
	p.t.Fatalf("features never became %s, got %s", want, p.features())
}

func runInBackground(t *testing.T, h *harness) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() { finished <- h.app.Run(ctx, "") }()
	waitForText(t, h.output, "Ctrl+C")
	return func() {
		cancel()
		select {
		case err := <-finished:
			if err != nil {
				t.Errorf("run: unexpected error %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the app did not stop")
		}
	}
}

func TestRun_VoiceInputFollowsWhisper(t *testing.T) {
	h := newHarness(t, "")
	whisperStopped := make(chan struct{})
	var stops atomic.Int32
	h.speech = func(context.Context) (speech, error) {
		return speech{transcriber: fakeTranscriber{}, done: whisperStopped, stop: func() { stops.Add(1) }}, nil
	}
	stop := runInBackground(t, h)
	phone := loginPhone(t, h)
	phone.waitForFeatures(`{"transcribe":true}`)

	close(whisperStopped)
	phone.waitForFeatures(`{"transcribe":false}`)

	stop()
	if count := stops.Load(); count != 1 {
		t.Errorf("whisper was stopped %d times, want once", count)
	}
}

func TestRun_WorksWithoutWhisper(t *testing.T) {
	h := newHarness(t, "")
	stop := runInBackground(t, h)
	if got := loginPhone(t, h).features(); got != `{"transcribe":false}` {
		t.Errorf("got %s, want voice input off", got)
	}
	stop()
}

func TestRun_StopWhileWhisperIsStarting(t *testing.T) {
	h := newHarness(t, "")
	sawCancel := make(chan struct{})
	h.speech = func(ctx context.Context) (speech, error) {
		<-ctx.Done()
		close(sawCancel)
		return speech{}, ctx.Err()
	}
	stop := runInBackground(t, h)
	stop()
	select {
	case <-sawCancel:
	default:
		t.Error("the app returned before whisper's start was cancelled")
	}
}
