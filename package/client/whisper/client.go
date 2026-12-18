package whisperClient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

const (
	_inferencePath   = "/inference"
	_responseFormat  = "json"
	_defaultTimeout  = 2 * time.Minute
	_maxErrorMessage = 200
)

var (
	ErrInvalidBaseURL      = errors.New("whisper server address must be an http or https URL")
	ErrEmptyAudio          = errors.New("audio is empty")
	ErrInvalidAudioFormat  = errors.New("audio format is not supported")
	ErrTranscriptionFailed = errors.New("whisper could not transcribe the audio")
)

type Client interface {
	Transcribe(ctx context.Context, req TranscribeRequest) (TranscribeResponse, error)
}

type Config struct {
	BaseURL  string
	Language string
	Timeout  time.Duration
}

type client struct {
	restyClient *resty.Client
	language    string
}

type TranscribeRequest struct {
	AudioDataBytes []byte
	AudioFormat    AudioFormat
}

type TranscribeResponse struct {
	Text string
}

type transcriptionBody struct {
	Text  string `json:"text"`
	Error string `json:"error"`
}

func NewClient(config Config) (Client, error) {
	address, err := url.Parse(strings.TrimSpace(config.BaseURL))
	if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.Host == "" {
		return nil, fmt.Errorf("%w: %q", ErrInvalidBaseURL, config.BaseURL)
	}
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = _defaultTimeout
	}
	restyClient := resty.New().
		SetBaseURL(strings.TrimRight(address.String(), "/")).
		SetTimeout(timeout)
	return &client{restyClient: restyClient, language: strings.TrimSpace(config.Language)}, nil
}

func (c *client) Transcribe(ctx context.Context, req TranscribeRequest) (TranscribeResponse, error) {
	if len(req.AudioDataBytes) == 0 {
		return TranscribeResponse{}, ErrEmptyAudio
	}
	if !req.AudioFormat.IsValid() {
		return TranscribeResponse{}, fmt.Errorf("%w: %q", ErrInvalidAudioFormat, req.AudioFormat)
	}

	fields := map[string]string{"response_format": _responseFormat}
	if c.language != "" {
		fields["language"] = c.language
	}
	res, err := c.restyClient.R().
		SetContext(ctx).
		SetMultipartField("file", req.AudioFormat.FileName(), req.AudioFormat.AudioContentType(), bytes.NewReader(req.AudioDataBytes)).
		SetMultipartFormData(fields).
		Post(_inferencePath)
	if err != nil {
		return TranscribeResponse{}, fmt.Errorf("send audio to whisper: %w", err)
	}
	if res.IsError() {
		return TranscribeResponse{}, fmt.Errorf("%w: status %d: %s", ErrTranscriptionFailed, res.StatusCode(), shorten(res.String()))
	}

	body, err := jsonUtils.FromStringToObject[transcriptionBody](res.String())
	if err != nil {
		return TranscribeResponse{}, fmt.Errorf("%w: read the answer: %w", ErrTranscriptionFailed, err)
	}
	if body.Error != "" {
		return TranscribeResponse{}, fmt.Errorf("%w: %s", ErrTranscriptionFailed, shorten(body.Error))
	}
	return TranscribeResponse{Text: strings.TrimSpace(body.Text)}, nil
}

func shorten(text string) string {
	text = strings.TrimSpace(text)
	if runes := []rune(text); len(runes) > _maxErrorMessage {
		return string(runes[:_maxErrorMessage]) + "…"
	}
	return text
}
