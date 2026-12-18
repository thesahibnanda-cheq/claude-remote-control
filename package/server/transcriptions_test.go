package httpServer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	transcribeService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/transcribe"
)

const testWAV = "RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00audio-samples"

type fakeTranscriber struct {
	text  string
	err   error
	calls int
	audio string
}

func (f *fakeTranscriber) Transcribe(_ context.Context, req transcribeService.TranscribeRequest) (transcribeService.TranscribeResponse, error) {
	f.calls++
	f.audio = string(req.Audio)
	return transcribeService.TranscribeResponse{Text: f.text}, f.err
}

func TestFeatures(t *testing.T) {
	client := newClient(t, &fakeProvider{}, &fakeReceiver{}).login()
	if got := decode[featuresBody](t, client.do(http.MethodGet, "/api/features", "")); !got.Transcribe {
		t.Error("with whisper: got transcribe off, want on")
	}
	client.server.SetTranscriber(nil)
	if got := decode[featuresBody](t, client.do(http.MethodGet, "/api/features", "")); got.Transcribe {
		t.Error("without whisper: got transcribe on, want off")
	}
}

func TestTranscriptions(t *testing.T) {
	transcriber := &fakeTranscriber{text: "fix the failing test"}
	client := newClient(t, &fakeProvider{}, &fakeReceiver{}).login()
	client.server.SetTranscriber(transcriber)
	response := client.send(http.MethodPost, "/api/transcriptions", "audio/wav", testWAV)
	if response.Code != http.StatusOK {
		t.Fatalf("got %d %s, want 200", response.Code, response.Body)
	}
	if got := decode[transcriptionBody](t, response); got.Text != "fix the failing test" {
		t.Errorf("got text %q", got.Text)
	}
	if transcriber.audio != testWAV {
		t.Errorf("whisper got %q, want the uploaded audio", transcriber.audio)
	}
}

func TestTranscriptions_Failures(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		serviceErr  error
		noWhisper   bool
		wantStatus  int
		wantCode    string
		wantCalls   int
	}{
		{"json body", "application/json", `{"audio":"x"}`, nil, false, http.StatusUnsupportedMediaType, "invalid", 0},
		{"mp3 body", "audio/mpeg", testWAV, nil, false, http.StatusUnsupportedMediaType, "invalid", 0},
		{"too long", "audio/wav", testWAV + strings.Repeat("x", transcribeService.MaxAudioBytes), nil, false, http.StatusRequestEntityTooLarge, "too_large", 0},
		{"whisper not running", "audio/wav", testWAV, nil, true, http.StatusServiceUnavailable, "unavailable", 0},
		{"empty recording", "audio/wav", testWAV, transcribeService.ErrEmptyAudio, false, http.StatusBadRequest, "empty_audio", 1},
		{"not wav", "audio/wav", testWAV, transcribeService.ErrNotWAV, false, http.StatusUnsupportedMediaType, "invalid_audio", 1},
		{"whisper failed", "audio/wav", testWAV, transcribeService.ErrWhisperFailed, false, http.StatusBadGateway, "transcription_failed", 1},
		{"unexpected", "audio/wav", testWAV, errors.New("boom"), false, http.StatusInternalServerError, "internal", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transcriber := &fakeTranscriber{err: tt.serviceErr}
			client := newClient(t, &fakeProvider{}, &fakeReceiver{}).login()
			client.server.SetTranscriber(transcriber)
			if tt.noWhisper {
				client.server.SetTranscriber(nil)
			}
			response := client.send(http.MethodPost, "/api/transcriptions", tt.contentType, tt.body)
			if response.Code != tt.wantStatus || decode[errorBody](t, response).Error.Code != tt.wantCode {
				t.Errorf("got %d %s, want %d %s", response.Code, response.Body, tt.wantStatus, tt.wantCode)
			}
			if transcriber.calls != tt.wantCalls {
				t.Errorf("whisper was reached %d times, want %d", transcriber.calls, tt.wantCalls)
			}
		})
	}
}

func TestTranscriptions_CancelledRequestWritesNothing(t *testing.T) {
	transcriber := &fakeTranscriber{err: context.Canceled}
	client := newClient(t, &fakeProvider{}, &fakeReceiver{}).login()
	client.server.SetTranscriber(transcriber)
	response := client.send(http.MethodPost, "/api/transcriptions", "audio/wav", testWAV)
	if response.Code != http.StatusOK || response.Body.Len() != 0 {
		t.Errorf("got %d %q, want nothing written for a request the phone gave up on", response.Code, response.Body)
	}
}

func TestTranscriptions_SlowUploadIsNotCutOff(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	remote, err := New(Config{Provider: &fakeProvider{}, Receiver: &fakeReceiver{}, Key: testKey, Port: port})
	if err != nil {
		t.Fatalf("create server: %v", err)
	}
	remote.SetTranscriber(&fakeTranscriber{text: "slow but fine"})
	server := &http.Server{Handler: remote.Handler(), ReadTimeout: 300 * time.Millisecond}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })

	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	post := func(path, contentType string, body io.Reader, cookie string) *http.Response {
		t.Helper()
		request, _ := http.NewRequest(http.MethodPost, base+path, body)
		request.Header.Set("Content-Type", contentType)
		request.Header.Set("Origin", base)
		if cookie != "" {
			request.Header.Set("Cookie", cookie)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return response
	}
	login := post("/api/login", "application/json", strings.NewReader(`{"key":"`+testKey+`"}`), "")
	_ = login.Body.Close()
	cookie, _, _ := strings.Cut(login.Header.Get("Set-Cookie"), ";")

	reader, writer := io.Pipe()
	go func() {
		for _, part := range []string{testWAV[:10], testWAV[10:20], testWAV[20:]} {
			time.Sleep(400 * time.Millisecond)
			_, _ = writer.Write([]byte(part))
		}
		_ = writer.Close()
	}()
	response := post("/api/transcriptions", "audio/wav", reader, cookie)
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "slow but fine") {
		t.Errorf("got %d %s, want the slow upload to be transcribed", response.StatusCode, body)
	}
}
