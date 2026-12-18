package whisperClient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type receivedUpload struct {
	method         string
	path           string
	fileName       string
	contentType    string
	audio          string
	responseFormat string
	language       string
	hasLanguage    bool
}

func startServer(t *testing.T, status int, body string) (*httptest.Server, *receivedUpload) {
	t.Helper()
	received := &receivedUpload{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.method, received.path = r.Method, r.URL.Path
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("read upload: %v", err)
		}
		if file, header, err := r.FormFile("file"); err == nil {
			audio, _ := io.ReadAll(file)
			received.fileName, received.contentType, received.audio = header.Filename, header.Header.Get("Content-Type"), string(audio)
		}
		received.responseFormat = r.FormValue("response_format")
		_, received.hasLanguage = r.MultipartForm.Value["language"]
		received.language = r.FormValue("language")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return server, received
}

func newTestClient(t *testing.T, config Config) Client {
	t.Helper()
	client, err := NewClient(config)
	if err != nil {
		t.Fatalf("create client: %v", err)
	}
	return client
}

func TestTranscribe_SendsTheAudio(t *testing.T) {
	tests := []struct {
		name        string
		format      AudioFormat
		language    string
		fileName    string
		contentType string
	}{
		{"wav", AudioFormatWav, "", "audio.wav", "audio/wav"},
		{"mp3 in hindi", AudioFormatMp3, "hi", "audio.mp3", "audio/mpeg"},
		{"flac", AudioFormatFlac, "auto", "audio.flac", "audio/flac"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, received := startServer(t, http.StatusOK, `{"text":" Ask not what your country can do for you.\n"}`)
			client := newTestClient(t, Config{BaseURL: server.URL + "/", Language: tt.language})
			got, err := client.Transcribe(context.Background(), TranscribeRequest{AudioDataBytes: []byte("RIFF-audio"), AudioFormat: tt.format})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Text != "Ask not what your country can do for you." {
				t.Errorf("got text %q", got.Text)
			}
			if received.method != http.MethodPost || received.path != "/inference" {
				t.Errorf("got %s %s, want POST /inference", received.method, received.path)
			}
			if received.fileName != tt.fileName || received.contentType != tt.contentType || received.audio != "RIFF-audio" {
				t.Errorf("got file %q (%s) with %q", received.fileName, received.contentType, received.audio)
			}
			if received.responseFormat != "json" {
				t.Errorf("got response format %q, want json", received.responseFormat)
			}
			if received.hasLanguage != (tt.language != "") || received.language != tt.language {
				t.Errorf("got language %q (sent %v), want %q", received.language, received.hasLanguage, tt.language)
			}
		})
	}
}

func TestTranscribe_Failures(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr error
		wantMsg string
	}{
		{"server refuses the audio", http.StatusBadRequest, "Invalid request", ErrTranscriptionFailed, "status 400: Invalid request"},
		{"error in the answer", http.StatusOK, `{"error":"failed to read audio data"}`, ErrTranscriptionFailed, "failed to read audio data"},
		{"answer is not json", http.StatusOK, `<html>`, ErrTranscriptionFailed, "read the answer"},
		{"server error with a long page", http.StatusInternalServerError, strings.Repeat("x", 5000), ErrTranscriptionFailed, "status 500"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server, _ := startServer(t, tt.status, tt.body)
			client := newTestClient(t, Config{BaseURL: server.URL})
			_, err := client.Transcribe(context.Background(), TranscribeRequest{AudioDataBytes: []byte("audio"), AudioFormat: AudioFormatWav})
			if !errors.Is(err, tt.wantErr) || !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("got error %v, want %v containing %q", err, tt.wantErr, tt.wantMsg)
			}
			if err != nil && len(err.Error()) > 400 {
				t.Errorf("got an error of %d characters, want a short one", len(err.Error()))
			}
		})
	}
}

func TestTranscribe_InvalidRequestsSendNothing(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests.Add(1) }))
	t.Cleanup(server.Close)
	client := newTestClient(t, Config{BaseURL: server.URL})
	tests := []struct {
		name    string
		req     TranscribeRequest
		wantErr error
	}{
		{"no audio", TranscribeRequest{AudioFormat: AudioFormatWav}, ErrEmptyAudio},
		{"unknown format", TranscribeRequest{AudioDataBytes: []byte("audio"), AudioFormat: "aac"}, ErrInvalidAudioFormat},
		{"no format", TranscribeRequest{AudioDataBytes: []byte("audio")}, ErrInvalidAudioFormat},
	}
	for _, tt := range tests {
		if _, err := client.Transcribe(context.Background(), tt.req); !errors.Is(err, tt.wantErr) {
			t.Errorf("%s: got error %v, want %v", tt.name, err, tt.wantErr)
		}
	}
	if count := requests.Load(); count != 0 {
		t.Errorf("sent %d requests, want none", count)
	}
}

func TestTranscribe_StopsWhenCancelledOrSlow(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})
	request := TranscribeRequest{AudioDataBytes: []byte("audio"), AudioFormat: AudioFormatWav}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := newTestClient(t, Config{BaseURL: server.URL}).Transcribe(ctx, request); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("cancelled: got error %v, want %v", err, context.DeadlineExceeded)
	}
	if _, err := newTestClient(t, Config{BaseURL: server.URL, Timeout: 100 * time.Millisecond}).Transcribe(context.Background(), request); err == nil {
		t.Error("slow server: got no error, want a timeout")
	}
	if took := time.Since(started); took > 3*time.Second {
		t.Errorf("took %v, want the requests to stop quickly", took)
	}
}

func TestNewClient(t *testing.T) {
	for _, address := range []string{"", "   ", "127.0.0.1:8080", "ftp://127.0.0.1:8080", "http://"} {
		if _, err := NewClient(Config{BaseURL: address}); !errors.Is(err, ErrInvalidBaseURL) {
			t.Errorf("%q: got error %v, want %v", address, err, ErrInvalidBaseURL)
		}
	}
	if _, err := NewClient(Config{BaseURL: "http://127.0.0.1:8080"}); err != nil {
		t.Errorf("valid address: unexpected error %v", err)
	}
}
