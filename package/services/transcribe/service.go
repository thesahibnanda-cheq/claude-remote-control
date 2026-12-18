package transcribeService

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	whisperClient "github.com/thesahibnanda-cheq/claude-remote-control/package/client/whisper"
)

const (
	MaxAudioBytes   = 8 << 20
	_wavHeaderBytes = 44
)

var (
	ErrEmptyAudio    = errors.New("the recording is empty")
	ErrNotWAV        = errors.New("the recording is not a WAV file")
	ErrAudioTooLarge = errors.New("the recording is too long")
	ErrWhisperFailed = errors.New("whisper could not turn the recording into text")
)

var _onlySoundPattern = regexp.MustCompile(`^(\s*(\[[^\]]*\]|\([^)]*\)))+\s*$`)

type Service interface {
	Transcribe(ctx context.Context, req TranscribeRequest) (TranscribeResponse, error)
}

type TranscribeRequest struct {
	Audio []byte
}

type TranscribeResponse struct {
	Text string
}

type whisperOutcome struct {
	text string
	err  error
}

type service struct {
	whisper whisperClient.Client
	slot    chan struct{}
}

func NewService(whisper whisperClient.Client) Service {
	return &service{whisper: whisper, slot: make(chan struct{}, 1)}
}

func (s *service) Transcribe(ctx context.Context, req TranscribeRequest) (TranscribeResponse, error) {
	if err := checkAudio(req.Audio); err != nil {
		return TranscribeResponse{}, err
	}
	if isSilent(req.Audio) {
		return TranscribeResponse{}, nil
	}
	select {
	case s.slot <- struct{}{}:
	case <-ctx.Done():
		return TranscribeResponse{}, ctx.Err()
	}

	finished := make(chan whisperOutcome, 1)
	go func() {
		defer func() { <-s.slot }()
		res, err := s.whisper.Transcribe(context.WithoutCancel(ctx), whisperClient.TranscribeRequest{AudioDataBytes: req.Audio, AudioFormat: whisperClient.AudioFormatWav})
		finished <- whisperOutcome{text: res.Text, err: err}
	}()

	var outcome whisperOutcome
	select {
	case outcome = <-finished:
	case <-ctx.Done():
		return TranscribeResponse{}, ctx.Err()
	}
	if outcome.err != nil {
		return TranscribeResponse{}, fmt.Errorf("%w: %w", ErrWhisperFailed, outcome.err)
	}
	text := strings.Join(strings.Fields(outcome.text), " ")
	if _onlySoundPattern.MatchString(text) {
		text = ""
	}
	return TranscribeResponse{Text: text}, nil
}

func checkAudio(audio []byte) error {
	switch {
	case len(audio) == 0:
		return ErrEmptyAudio
	case !isWAV(audio):
		return ErrNotWAV
	case len(audio) <= _wavHeaderBytes:
		return ErrEmptyAudio
	case len(audio) > MaxAudioBytes:
		return ErrAudioTooLarge
	}
	return nil
}

func isWAV(audio []byte) bool {
	return len(audio) >= 12 && bytes.Equal(audio[0:4], []byte("RIFF")) && bytes.Equal(audio[8:12], []byte("WAVE"))
}
