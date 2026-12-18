package receiverService

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
)

const (
	_questionHistory = "-500"
	_startupScreen   = "startup screen"
)

var _freeTextOptions = []string{"Type something", "Tell Claude what to change"}

var (
	_dialogTopPattern = regexp.MustCompile(`^[─▔]{10,}\s*$`)
	_innerRulePattern = regexp.MustCompile(`^\s*[─╌]{10,}\s*$`)
	_planFilePattern  = regexp.MustCompile(`/plans/([0-9A-Za-z_-]+)\.md`)
	_optionPattern    = regexp.MustCompile(`^([\s❯]*)(\d)\.\s+(.*\S)\s*$`)
	_keyHintPattern   = regexp.MustCompile(`(?i)\b(enter|esc) to [a-z]+`)
)

var _answerKeys = map[string]string{
	"up": "Up", "down": "Down", "left": "Left", "right": "Right", "space": "Space", "enter": "Enter", "escape": "Escape",
	"1": "1", "2": "2", "3": "3", "4": "4", "5": "5", "6": "6", "7": "7", "8": "8", "9": "9",
}

type QuestionOption struct {
	Key    string
	Label  string
	Detail string
}

type Question struct {
	ID      string
	Text    string
	Plan    string
	Options []QuestionOption
}

type GetQuestionRequest struct {
	SessionID string
}

type GetQuestionResponse struct {
	IsWaiting  bool
	WaitingFor string
	Question   Question
}

type AnswerQuestionRequest struct {
	SessionID  string
	QuestionID string
	Key        string
}

func (s *service) GetQuestion(ctx context.Context, req GetQuestionRequest) (GetQuestionResponse, error) {
	res, _, err := s.readQuestion(ctx, req.SessionID)
	if err == nil && res.IsWaiting {
		s.rememberQuestion(res.Question)
	}
	return res, err
}

func (s *service) AnswerQuestion(ctx context.Context, req AnswerQuestionRequest) error {
	key, isAllowed := _answerKeys[req.Key]
	if !isAllowed {
		return ErrKeyNotAllowed
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	current, pane, err := s.readQuestion(ctx, req.SessionID)
	if err != nil {
		return err
	}
	if !current.IsWaiting || current.Question.ID != req.QuestionID {
		seen, isKnown := s.rememberedQuestion(req.QuestionID)
		log.Printf("answer refused, the question changed: %s", describeQuestionChange(seen, isKnown, current))
		return ErrQuestionChanged
	}
	if _, err := runTmux(ctx, "", "send-keys", "-t", pane, key); err != nil {
		return err
	}
	time.Sleep(_renderDelay)
	return nil
}

func (s *service) readQuestion(ctx context.Context, sessionID string) (res GetQuestionResponse, pane string, err error) {
	if sessionID == "" {
		return res, "", ErrSessionIDRequired
	}
	pane, session, err := findPane(ctx, sessionID)
	isStartup := false
	if errors.Is(err, ErrSessionNotFound) {
		if startingPane, isStarting := s.startingPane(ctx, sessionID); isStarting {
			pane, err, isStartup = startingPane, nil, true
			session.Status, session.WaitingFor = _waitingStatus, _startupScreen
		}
	}
	if err != nil || session.Status != _waitingStatus {
		return res, pane, err
	}
	screen, err := runTmux(ctx, "", "capture-pane", "-p", "-S", _questionHistory, "-t", pane)
	if err != nil {
		return res, pane, err
	}
	if findPermissionMode(screen) != "" {
		return res, pane, nil
	}
	question := parseQuestion(screen)
	if isStartup && !isStartupQuestion(screen, question) {
		return res, pane, nil
	}
	if match := _planFilePattern.FindStringSubmatch(footerOf(screen)); match != nil {
		if plan, err := claudeUtils.ReadPlan(match[1]); err == nil {
			question.Plan = plan
			question.Text = question.Text[strings.LastIndex(question.Text, "\n")+1:]
		}
	}
	return GetQuestionResponse{IsWaiting: true, WaitingFor: session.WaitingFor, Question: question}, pane, nil
}

func parseQuestion(screen string) Question {
	lines := strings.Split(strings.TrimRight(screen, "\n "), "\n")
	start := 0
	for i, line := range lines {
		if _dialogTopPattern.MatchString(line) && i < len(lines)-1 {
			start = i + 1
		}
	}
	lines = lines[start:]

	textEnd := len(lines)
	var options []QuestionOption
	for i := len(lines) - 1; i >= 0; i-- {
		if match := _optionPattern.FindStringSubmatch(lines[i]); match != nil && match[2] == "1" {
			textEnd = i
			options = parseOptions(lines[i:])
			break
		}
	}

	question := Question{Text: cleanQuestionText(lines[:textEnd]), Options: options}
	content := question.Text
	for _, option := range options {
		content += "\x00" + option.Key + "\x00" + option.Label + "\x00" + option.Detail
	}
	hash := sha256.Sum256([]byte(strings.ReplaceAll(content, "❯", " ")))
	question.ID = hex.EncodeToString(hash[:])
	return question
}

func parseOptions(lines []string) []QuestionOption {
	var options []QuestionOption
	keyColumn := 0
	for _, line := range lines {
		match := _optionPattern.FindStringSubmatch(line)
		if match != nil && match[2] == strconv.Itoa(len(options)+1) {
			keyColumn = utf8.RuneCountInString(match[1])
			options = append(options, QuestionOption{Key: match[2], Label: match[3]})
			continue
		}
		detail := strings.TrimSpace(line)
		if detail == "" || len(options) == 0 || indentOf(line) <= keyColumn {
			break
		}
		last := &options[len(options)-1]
		last.Detail = strings.TrimSpace(last.Detail + " " + detail)
	}

	kept := options[:0]
	for _, option := range options {
		if !needsTyping(option.Label) {
			kept = append(kept, option)
		}
	}
	return kept
}

func needsTyping(label string) bool {
	label = strings.TrimPrefix(label, "[ ] ")
	for _, option := range _freeTextOptions {
		if strings.HasPrefix(label, option) {
			return true
		}
	}
	return false
}

func cleanQuestionText(lines []string) string {
	var kept []string
	indent := -1
	for _, line := range lines {
		if _innerRulePattern.MatchString(line) {
			continue
		}
		line = strings.TrimRight(line, " ")
		if line != "" && (indent < 0 || indentOf(line) < indent) {
			indent = indentOf(line)
		}
		if line != "" || (len(kept) > 0 && kept[len(kept)-1] != "") {
			kept = append(kept, line)
		}
	}
	for i, line := range kept {
		if line != "" {
			kept[i] = line[indent:]
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

func (s *service) startingPane(ctx context.Context, sessionID string) (string, bool) {
	s.openedMu.Lock()
	opened := append([]OpenedSession(nil), s.opened...)
	s.openedMu.Unlock()
	for _, session := range opened {
		if session.SessionID == sessionID && session.IsOwned && hasTmuxSession(ctx, session.TmuxSession) {
			return "=" + session.TmuxSession + ":", true
		}
	}
	return "", false
}

func isStartupQuestion(screen string, question Question) bool {
	return len(question.Options) > 0 || _keyHintPattern.MatchString(footerOf(screen))
}
