package httpServer

import (
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"time"

	providerService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/provider"
	receiverService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/receiver"
	transcribeService "github.com/thesahibnanda-cheq/claude-remote-control/package/services/transcribe"
	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

const (
	_maxBodyBytes  = 1 << 20
	_waitingStatus = "waiting"
)

var _sessionIDPattern = regexp.MustCompile(`^[0-9A-Za-z_-]{1,100}$`)

type loginBody struct {
	Key string `json:"key"`
}

type sessionBody struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Directory  string    `json:"directory"`
	IsLive     bool      `json:"isLive"`
	Status     string    `json:"status"`
	WaitingFor string    `json:"waitingFor"`
	Time       time.Time `json:"time"`
}

type sessionsBody struct {
	Sessions []sessionBody `json:"sessions"`
}

type messageBody struct {
	Role   string    `json:"role"`
	Text   string    `json:"text,omitempty"`
	HTML   string    `json:"html,omitempty"`
	Plan   bool      `json:"plan,omitempty"`
	SentAt time.Time `json:"sentAt"`
}

type chatBody struct {
	Total    int           `json:"total"`
	Messages []messageBody `json:"messages"`
}

type openBody struct {
	Interrupt bool `json:"interrupt"`
}

type openedBody struct {
	IsAlreadyOpen bool `json:"isAlreadyOpen"`
}

type promptBody struct {
	Prompt string `json:"prompt"`
	Plan   bool   `json:"plan"`
}

type promptSentBody struct {
	SentAt time.Time `json:"sentAt"`
}

type replyBody struct {
	Prompt     string    `json:"prompt"`
	PromptedAt time.Time `json:"promptedAt"`
	HTML       string    `json:"html"`
	Updates    []string  `json:"updates"`
	IsFinished bool      `json:"isFinished"`
	Status     string    `json:"status"`
	WaitingFor string    `json:"waitingFor"`
}

type optionBody struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

type questionBody struct {
	IsWaiting  bool         `json:"isWaiting"`
	WaitingFor string       `json:"waitingFor"`
	ID         string       `json:"id"`
	Text       string       `json:"text"`
	PlanHTML   string       `json:"planHtml"`
	Options    []optionBody `json:"options"`
}

type answerBody struct {
	QuestionID string `json:"questionId"`
	Key        string `json:"key"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

var _knownErrors = []struct {
	err     error
	status  int
	code    string
	message string
}{
	{receiverService.ErrSessionBusy, http.StatusConflict, "busy", "Claude is in the middle of something in this chat."},
	{receiverService.ErrSessionNotInTmux, http.StatusConflict, "not_open", "This chat is not open for remote control."},
	{receiverService.ErrSessionNotFound, http.StatusConflict, "not_open", "This chat is not open for remote control."},
	{receiverService.ErrClaudeNotRunning, http.StatusConflict, "not_open", "Claude closed in this chat."},
	{receiverService.ErrClaudeNotReady, http.StatusConflict, "not_ready", "Claude is waiting for an answer before it can continue."},
	{receiverService.ErrQuestionChanged, http.StatusConflict, "question_changed", "Claude is no longer asking this question."},
	{receiverService.ErrBackgroundSession, http.StatusConflict, "background", "This is a background session. It can only be read here."},
	{receiverService.ErrSessionDidNotClose, http.StatusConflict, "did_not_close", "The chat did not close in its other terminal. Try again."},
	{receiverService.ErrDirectoryNotFound, http.StatusConflict, "folder_missing", "The folder of this chat no longer exists on your Mac."},
	{receiverService.ErrKeyNotAllowed, http.StatusBadRequest, "invalid", "This key cannot be sent to Claude."},
	{receiverService.ErrPromptRequired, http.StatusBadRequest, "prompt_required", "Write a message first."},
	{receiverService.ErrOldSessionNotFound, http.StatusNotFound, "not_found", "This chat was not found on your Mac."},
	{claudeUtils.ErrTranscriptNotFound, http.StatusNotFound, "not_found", "This chat has no saved messages."},
	{transcribeService.ErrEmptyAudio, http.StatusBadRequest, "empty_audio", "The recording is empty."},
	{transcribeService.ErrNotWAV, http.StatusUnsupportedMediaType, "invalid_audio", "This recording could not be read."},
	{transcribeService.ErrAudioTooLarge, http.StatusRequestEntityTooLarge, "too_large", "This recording is too long."},
	{transcribeService.ErrWhisperFailed, http.StatusBadGateway, "transcription_failed", "Whisper could not turn this recording into text. Try again."},
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	res, err := s.provider.GetAllSessions(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	body := sessionsBody{Sessions: make([]sessionBody, 0, len(res.Sessions))}
	for _, session := range res.Sessions {
		at := session.EndedAt
		if session.IsLive {
			at = session.StartedAt
		}
		body.Sessions = append(body.Sessions, sessionBody{
			ID: session.SessionID, Title: session.Title, Directory: session.Directory,
			IsLive: session.IsLive, Status: session.Status, WaitingFor: session.WaitingFor, Time: at,
		})
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) getChat(w http.ResponseWriter, r *http.Request) {
	id, ok := readSessionID(w, r)
	if !ok {
		return
	}
	limit := 0
	if value := r.URL.Query().Get("limit"); value != "" {
		var err error
		if limit, err = strconv.Atoi(value); err != nil || limit < 1 {
			writeError(w, http.StatusBadRequest, "invalid", "The limit must be a positive number.")
			return
		}
	}
	res, err := s.provider.GetChat(r.Context(), providerService.GetChatRequest{SessionID: id})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	messages := res.Messages
	if limit > 0 && len(messages) > limit {
		messages = messages[len(messages)-limit:]
	}
	body := chatBody{Total: len(res.Messages), Messages: make([]messageBody, 0, len(messages))}
	for _, message := range messages {
		item := messageBody{Role: string(message.Role), SentAt: message.SentAt, Plan: message.IsPlan}
		if message.Role == claudeUtils.RoleClaude {
			item.HTML = s.render(message.Text)
		} else {
			item.Text = message.Text
		}
		body.Messages = append(body.Messages, item)
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) getReply(w http.ResponseWriter, r *http.Request) {
	id, ok := readSessionID(w, r)
	if !ok {
		return
	}
	var sentAfter time.Time
	if value := r.URL.Query().Get("sentAfter"); value != "" {
		var err error
		if sentAfter, err = time.Parse(time.RFC3339Nano, value); err != nil {
			writeError(w, http.StatusBadRequest, "invalid", "The time is not valid.")
			return
		}
	}
	res, err := s.provider.GetReply(r.Context(), providerService.GetReplyRequest{SessionID: id, SentAfter: sentAfter})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	body := replyBody{
		Prompt: res.Prompt, PromptedAt: res.PromptedAt, HTML: s.render(res.Reply), Updates: make([]string, 0, len(res.Updates)),
		IsFinished: res.IsFinished, Status: res.Status, WaitingFor: res.WaitingFor,
	}
	for _, update := range res.Updates {
		body.Updates = append(body.Updates, s.render(update))
	}
	if body.Status == "" {
		startup, err := s.receiver.GetQuestion(r.Context(), receiverService.GetQuestionRequest{SessionID: id})
		if err == nil && startup.IsWaiting {
			body.Status, body.WaitingFor, body.IsFinished = _waitingStatus, startup.WaitingFor, false
		}
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) openSession(w http.ResponseWriter, r *http.Request) {
	id, ok := readSessionID(w, r)
	if !ok {
		return
	}
	body, ok := readBody[openBody](w, r)
	if !ok {
		return
	}
	res, err := s.receiver.TakeOverSession(r.Context(), receiverService.TakeOverSessionRequest{SessionID: id, IsInterruptAllowed: body.Interrupt})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, openedBody{IsAlreadyOpen: res.IsAlreadyOpen})
}

func (s *Server) sendPrompt(w http.ResponseWriter, r *http.Request) {
	id, ok := readSessionID(w, r)
	if !ok {
		return
	}
	body, ok := readBody[promptBody](w, r)
	if !ok {
		return
	}
	res, err := s.receiver.ExecutePrompt(r.Context(), receiverService.ExecutePromptRequest{SessionID: id, Prompt: body.Prompt, IsPlanMode: body.Plan})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, promptSentBody{SentAt: res.SentAt})
}

func (s *Server) getQuestion(w http.ResponseWriter, r *http.Request) {
	id, ok := readSessionID(w, r)
	if !ok {
		return
	}
	res, err := s.receiver.GetQuestion(r.Context(), receiverService.GetQuestionRequest{SessionID: id})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	body := questionBody{
		IsWaiting: res.IsWaiting, WaitingFor: res.WaitingFor, ID: res.Question.ID, Text: res.Question.Text,
		Options: make([]optionBody, 0, len(res.Question.Options)),
	}
	if res.Question.Plan != "" {
		body.PlanHTML = s.render(res.Question.Plan)
	}
	for _, option := range res.Question.Options {
		body.Options = append(body.Options, optionBody{Key: option.Key, Label: option.Label, Detail: option.Detail})
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) answerQuestion(w http.ResponseWriter, r *http.Request) {
	id, ok := readSessionID(w, r)
	if !ok {
		return
	}
	body, ok := readBody[answerBody](w, r)
	if !ok {
		return
	}
	err := s.receiver.AnswerQuestion(r.Context(), receiverService.AnswerQuestionRequest{SessionID: id, QuestionID: body.QuestionID, Key: body.Key})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

func readSessionID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !_sessionIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid", "The session ID is not valid.")
		return "", false
	}
	return id, true
}

func readBody[T any](w http.ResponseWriter, r *http.Request) (body T, ok bool) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, _maxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "This message is too long.")
		} else {
			writeError(w, http.StatusBadRequest, "invalid", "The request could not be read.")
		}
		return body, false
	}
	body, err = jsonUtils.FromStringToObject[T](string(data))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "The request is not valid JSON.")
		return body, false
	}
	return body, true
}

func writeServiceError(w http.ResponseWriter, err error) {
	for _, known := range _knownErrors {
		if errors.Is(err, known.err) {
			writeError(w, known.status, known.code, known.message)
			return
		}
	}
	log.Printf("request failed: %v", err)
	writeError(w, http.StatusInternalServerError, "internal", "Something went wrong on your Mac.")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}

func writeJSON[T any](w http.ResponseWriter, status int, body T) {
	content, err := jsonUtils.FromObjectToString(body)
	if err != nil {
		log.Printf("write response: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, content)
}
