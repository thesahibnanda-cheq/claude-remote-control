package httpServer

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	transcribeService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/transcribe"
)

const (
	_uploadTimeout      = 5 * time.Minute
	_transcriptionsPath = "/api/transcriptions"
	_jsonType           = "application/json"
	_wavType            = "audio/wav"
)

type featuresBody struct {
	Transcribe bool `json:"transcribe"`
}

type transcriptionBody struct {
	Text string `json:"text"`
}

func acceptedType(path string) string {
	if path == _transcriptionsPath {
		return _wavType
	}
	return _jsonType
}

func (s *Server) getFeatures(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, featuresBody{Transcribe: s.transcriberOrNil() != nil})
}

func (s *Server) transcribe(w http.ResponseWriter, r *http.Request) {
	transcriber := s.transcriberOrNil()
	if transcriber == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Voice input is not available. Whisper is not running on your Mac.")
		return
	}
	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(_uploadTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		log.Printf("extend upload time: %v", err)
	}
	audio, err := io.ReadAll(http.MaxBytesReader(w, r.Body, transcribeService.MaxAudioBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "This recording is too long.")
		} else {
			writeError(w, http.StatusBadRequest, "invalid", "The recording could not be read.")
		}
		return
	}
	res, err := transcriber.Transcribe(r.Context(), transcribeService.TranscribeRequest{Audio: audio})
	if errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, transcriptionBody{Text: res.Text})
}
