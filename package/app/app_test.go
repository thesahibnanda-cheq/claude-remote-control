package remoteApp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	providerService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/provider"
	receiverService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/receiver"
)

type fakeReceiver struct {
	receiverService.Service
	mu        sync.Mutex
	takeOvers []receiverService.TakeOverSessionRequest
	openErr   error
	isBusy    bool
	opened    []receiverService.OpenedSession
	closed    int
}

func (f *fakeReceiver) TakeOverSession(_ context.Context, req receiverService.TakeOverSessionRequest) (receiverService.OpenSessionResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.takeOvers = append(f.takeOvers, req)
	if f.isBusy && !req.IsInterruptAllowed {
		return receiverService.OpenSessionResponse{}, receiverService.ErrSessionBusy
	}
	if f.openErr != nil && !errors.Is(f.openErr, receiverService.ErrClaudeNotReady) {
		return receiverService.OpenSessionResponse{}, f.openErr
	}
	f.opened = []receiverService.OpenedSession{{TmuxSession: "claude-id", SessionID: req.SessionID, IsOpen: true, IsOwned: true}}
	return receiverService.OpenSessionResponse{TmuxSession: "claude-id"}, f.openErr
}

func (f *fakeReceiver) OpenedSessions(context.Context) []receiverService.OpenedSession {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]receiverService.OpenedSession(nil), f.opened...)
}

func (f *fakeReceiver) CloseOpenedSessions(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
	for i := range f.opened {
		f.opened[i].IsOpen = false
	}
	return nil
}

func (f *fakeReceiver) exitClaude(finalID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened[0].IsOpen = false
	f.opened[0].SessionID = finalID
}

type safeBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *safeBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(data)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

type harness struct {
	app           *App
	receiver      *fakeReceiver
	output        *safeBuffer
	clipboard     string
	attached      []string
	tunnelStops   int
	tunnelStopped chan struct{}
	tunnelErr     error
	onAttach      func()
	speech        func(ctx context.Context) (speech, error)
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find free port: %v", err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func newHarness(t *testing.T, input string) *harness {
	t.Helper()
	h := &harness{receiver: &fakeReceiver{}, output: &safeBuffer{}, tunnelStopped: make(chan struct{})}
	h.app = &App{
		Port:     freePort(t),
		provider: providerService.NewService(),
		receiver: h.receiver,
		input:    strings.NewReader(input),
		output:   h.output,
		startTunnel: func(context.Context, int) (tunnel, error) {
			if h.tunnelErr != nil {
				return tunnel{}, h.tunnelErr
			}
			return tunnel{url: "https://four-words.trycloudflare.com", done: h.tunnelStopped, stop: func() { h.tunnelStops++ }}, nil
		},
		copyText: func(_ context.Context, text string) error { h.clipboard = text; return nil },
		attach: func(_ context.Context, name string) {
			h.attached = append(h.attached, name)
			if h.onAttach != nil {
				h.onAttach()
			}
		},
		decorate:     func(context.Context, string, string) {},
		keepAwake:    func() func() { return func() {} },
		refreshDelay: 20 * time.Millisecond,
	}
	h.app.startSpeech = func(ctx context.Context) (speech, error) {
		if h.speech == nil {
			return speech{}, errors.New("whisper-server is not installed")
		}
		return h.speech(ctx)
	}
	return h
}

func waitForText(t *testing.T, output *safeBuffer, text string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if strings.Contains(output.String(), text) {
			return
		}
	}
	t.Fatalf("never printed %q, got:\n%s", text, output)
}

func TestRun_ExitInClaudeEndsEverything(t *testing.T) {
	h := newHarness(t, "")
	h.onAttach = func() { h.receiver.exitClaude("id-after-clear") }
	if err := h.app.Run(context.Background(), "id"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(h.clipboard, "https://four-words.trycloudflare.com/id#key=") || len(h.clipboard) < 80 {
		t.Errorf("got clipboard %q", h.clipboard)
	}
	if len(h.attached) != 1 || h.attached[0] != "claude-id" || h.tunnelStops != 1 {
		t.Errorf("got attached %v and %d tunnel stops", h.attached, h.tunnelStops)
	}
	if output := h.output.String(); !strings.HasSuffix(output, "Session ID: id-after-clear\nResume with: claude --resume id-after-clear\nContinue from phone: claude --remoteControl id-after-clear\n") {
		t.Errorf("got output:\n%s", output)
	}
	if _, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", portText(h.app.Port)), time.Second); err == nil {
		t.Error("the server is still running")
	}
}

func TestRun_DetachedKeepsRunningUntilInterrupted(t *testing.T) {
	h := newHarness(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- h.app.Run(ctx, "id") }()
	waitForText(t, h.output, "Ctrl+C")

	response, err := http.Get("http://127.0.0.1:" + portText(h.app.Port) + "/")
	if err != nil {
		t.Fatalf("server is not reachable: %v", err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Errorf("got status %d", response.StatusCode)
	}
	select {
	case err := <-finished:
		t.Fatalf("stopped by itself: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	cancel()
	if err := <-finished; err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if h.receiver.closed != 1 || h.tunnelStops != 1 || !strings.Contains(h.output.String(), "Session ID: id\n") {
		t.Errorf("got %d closes, %d tunnel stops and output:\n%s", h.receiver.closed, h.tunnelStops, h.output)
	}
}

func TestRun_DetachedStopsWhenClaudeExits(t *testing.T) {
	h := newHarness(t, "")
	finished := make(chan error, 1)
	go func() { finished <- h.app.Run(context.Background(), "id") }()
	waitForText(t, h.output, "Ctrl+C")
	h.receiver.exitClaude("id")
	select {
	case err := <-finished:
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("kept running after claude exited")
	}
}

func TestRun_WithoutSession(t *testing.T) {
	h := newHarness(t, "")
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() { finished <- h.app.Run(ctx, "") }()
	waitForText(t, h.output, "Ctrl+C")
	close(h.tunnelStopped)
	waitForText(t, h.output, "link stopped working")
	cancel()
	if err := <-finished; err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(h.clipboard, "https://four-words.trycloudflare.com/#key=") {
		t.Errorf("got clipboard %q", h.clipboard)
	}
	if len(h.receiver.takeOvers) != 0 || len(h.attached) != 0 {
		t.Errorf("a session was opened: %v", h.receiver.takeOvers)
	}
}

func TestRun_BusySession(t *testing.T) {
	for input, wantOpen := range map[string]bool{"y\n": true, "YES\n": true, "n\n": false, "\n": false, "": false} {
		t.Run(input, func(t *testing.T) {
			h := newHarness(t, input)
			h.receiver.isBusy = true
			h.onAttach = func() { h.receiver.exitClaude("id") }
			err := h.app.Run(context.Background(), "id")
			if wantOpen && (err != nil || len(h.receiver.takeOvers) != 2 || !h.receiver.takeOvers[1].IsInterruptAllowed) {
				t.Errorf("got %v, %+v, want the session opened", err, h.receiver.takeOvers)
			}
			if !wantOpen && (!errors.Is(err, receiverService.ErrSessionBusy) || len(h.receiver.takeOvers) != 1) {
				t.Errorf("got %v, %+v, want the session left alone", err, h.receiver.takeOvers)
			}
			if h.tunnelStops != 1 {
				t.Errorf("got %d tunnel stops, want 1", h.tunnelStops)
			}
		})
	}
}

func TestRun_FailuresLeaveSessionsAlone(t *testing.T) {
	t.Run("no tunnel", func(t *testing.T) {
		h := newHarness(t, "")
		h.tunnelErr = errors.New("no network")
		if err := h.app.Run(context.Background(), "id"); !errors.Is(err, h.tunnelErr) {
			t.Errorf("got error %v, want %v", err, h.tunnelErr)
		}
		if len(h.receiver.takeOvers) != 0 {
			t.Error("the session was touched")
		}
	})

	t.Run("port in use", func(t *testing.T) {
		h := newHarness(t, "")
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", portText(h.app.Port)))
		if err != nil {
			t.Fatalf("use port: %v", err)
		}
		defer listener.Close()
		if err := h.app.Run(context.Background(), "id"); !errors.Is(err, ErrPortInUse) {
			t.Errorf("got error %v, want %v", err, ErrPortInUse)
		}
		if len(h.receiver.takeOvers) != 0 || h.tunnelStops != 0 {
			t.Error("something was started")
		}
	})

	t.Run("a startup question still attaches", func(t *testing.T) {
		h := newHarness(t, "")
		h.receiver.openErr = receiverService.ErrClaudeNotReady
		h.onAttach = func() { h.receiver.exitClaude("id") }
		if err := h.app.Run(context.Background(), "id"); err != nil || len(h.attached) != 1 {
			t.Errorf("got %v and attached %v, want the session shown", err, h.attached)
		}
	})
}
