package receiverService

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
	execUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/exec"
)

const (
	_promptBuffer   = "claude-remote-prompt"
	_clearRepeats   = "20"
	_submitDelay    = 300 * time.Millisecond
	_renderDelay    = 500 * time.Millisecond
	_modeDelay      = 300 * time.Millisecond
	_planCommand    = "/plan "
	_bypassMode     = "bypass permissions"
	_manualMode     = "manual mode"
	_planMode       = "plan mode"
	_waitingStatus  = "waiting"
	_idleStatus     = "idle"
	_maxModePresses = 8
	_footerLines    = 3
)

var (
	ErrSessionIDRequired            = errors.New("session id is required")
	ErrPromptRequired               = errors.New("prompt is required")
	ErrSessionNotFound              = errors.New("no running claude session has this id")
	ErrOldSessionNotFound           = errors.New("no old claude session has this id")
	ErrDirectoryNotFound            = errors.New("the folder of the claude session does not exist")
	ErrSessionNotInTmux             = errors.New("the claude session is not running inside tmux")
	ErrClaudeNotRunning             = errors.New("claude is not running in the session")
	ErrClaudeNotReady               = errors.New("claude is not ready for a prompt, a dialog may be open")
	ErrSessionBusy                  = errors.New("claude is in the middle of something in this session")
	ErrBackgroundSession            = errors.New("background claude sessions cannot be moved into tmux")
	ErrSessionDidNotClose           = errors.New("the open claude session did not close in time")
	ErrQuestionChanged              = errors.New("claude is no longer asking this question")
	ErrKeyNotAllowed                = errors.New("this key cannot be sent to claude")
	ErrPlanModeWithBypassPermission = errors.New("plan mode and bypass permission cannot be used together")
	ErrBypassPermissionUnavailable  = errors.New("bypass permission is unavailable, start claude with --allow-dangerously-skip-permissions")
	errModeUnavailable              = errors.New("permission mode is not available")
)

var _modePattern = regexp.MustCompile(`(manual mode|accept edits|plan mode|auto mode|don.t ask|bypass permissions) on`)

var _settingModes = map[string]string{
	"default":           _manualMode,
	"acceptEdits":       "accept edits",
	"plan":              _planMode,
	"auto":              "auto mode",
	"dontAsk":           "don't ask",
	"bypassPermissions": _bypassMode,
}

var _shells = map[string]bool{
	"ash": true, "bash": true, "dash": true, "fish": true, "ksh": true, "sh": true, "zsh": true,
}

type Service interface {
	ExecutePrompt(ctx context.Context, req ExecutePromptRequest) (ExecutePromptResponse, error)
	OpenSession(ctx context.Context, req OpenSessionRequest) (OpenSessionResponse, error)
	TakeOverSession(ctx context.Context, req TakeOverSessionRequest) (OpenSessionResponse, error)
	GetQuestion(ctx context.Context, req GetQuestionRequest) (GetQuestionResponse, error)
	AnswerQuestion(ctx context.Context, req AnswerQuestionRequest) error
	OpenedSessions(ctx context.Context) []OpenedSession
	CloseOpenedSessions(ctx context.Context) error
}

type service struct {
	mu          sync.Mutex
	openMu      sync.Mutex
	openTimeout time.Duration
	openedMu    sync.Mutex
	opened      []OpenedSession
	seenMu      sync.Mutex
	seen        map[string]Question
}

func NewService() Service {
	return &service{openTimeout: _openTimeout}
}

type ExecutePromptRequest struct {
	SessionID                     string
	Prompt                        string
	IsPlanMode                    bool
	IsDangerouslyByPassPermission bool
}

type ExecutePromptResponse struct {
	Response string
	SentAt   time.Time
}

func (s *service) ExecutePrompt(ctx context.Context, req ExecutePromptRequest) (res ExecutePromptResponse, err error) {
	prompt := cleanPrompt(req.Prompt)
	switch {
	case req.SessionID == "":
		return res, ErrSessionIDRequired
	case prompt == "":
		return res, ErrPromptRequired
	case req.IsPlanMode && req.IsDangerouslyByPassPermission:
		return res, ErrPlanModeWithBypassPermission
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	target, session, err := findPane(ctx, req.SessionID)
	if _, isStarting := s.startingPane(ctx, req.SessionID); errors.Is(err, ErrSessionNotFound) && isStarting {
		return res, ErrClaudeNotReady
	}
	if err != nil {
		return res, err
	}
	if session.Status == _waitingStatus {
		return res, fmt.Errorf("%w: %s", ErrClaudeNotReady, session.WaitingFor)
	}
	program, err := runTmux(ctx, "", "display-message", "-p", "-t", target, "#{pane_current_command}")
	if err != nil {
		return res, err
	}
	if _shells[strings.TrimSpace(program)] {
		return res, ErrClaudeNotRunning
	}

	if _, err = runTmux(ctx, "", "send-keys", "-t", target, "C-e"); err != nil {
		return res, err
	}
	if _, err = runTmux(ctx, "", "send-keys", "-t", target, "-N", _clearRepeats, "C-u"); err != nil {
		return res, err
	}
	isPlanCommandNeeded, err := selectPermissionMode(ctx, target, req, session.Directory)
	if err != nil {
		return res, err
	}

	if _, err = runTmux(ctx, prompt, "load-buffer", "-b", _promptBuffer, "-"); err != nil {
		return res, err
	}
	if isPlanCommandNeeded {
		if _, err = runTmux(ctx, "", "send-keys", "-t", target, "-l", _planCommand); err != nil {
			return res, err
		}
	}
	if _, err = runTmux(ctx, "", "paste-buffer", "-p", "-d", "-b", _promptBuffer, "-t", target); err != nil {
		return res, err
	}
	time.Sleep(_submitDelay)
	res.SentAt = time.Now().Truncate(time.Millisecond)
	if _, err = runTmux(ctx, "", "send-keys", "-t", target, "Enter"); err != nil {
		return res, err
	}
	time.Sleep(_renderDelay)

	res.Response, err = runTmux(ctx, "", "capture-pane", "-p", "-t", target)
	return res, err
}

func findPane(ctx context.Context, sessionID string) (string, claudeUtils.LiveSession, error) {
	sessions, err := claudeUtils.ListLiveSessions(ctx)
	if err != nil {
		return "", claudeUtils.LiveSession{}, err
	}

	result := ErrSessionNotFound
	for _, session := range sessions {
		if session.SessionID != sessionID || session.PID == 0 {
			continue
		}
		pane, err := findPaneOfProcess(ctx, session.PID)
		if err == nil {
			return pane, session, nil
		}
		result = err
	}
	return "", claudeUtils.LiveSession{}, result
}

func findPaneOfProcess(ctx context.Context, pid int) (string, error) {
	terminal, err := runCommand(ctx, "", "ps", "-o", "tty=", "-p", strconv.Itoa(pid))
	if err != nil {
		return "", err
	}
	panes, err := runTmux(ctx, "", "list-panes", "-a", "-F", "#{pane_tty} #{pane_id}")
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrSessionNotInTmux, err)
	}
	for _, line := range strings.Split(panes, "\n") {
		if paneTerminal, pane, found := strings.Cut(line, " "); found && paneTerminal == "/dev/"+strings.TrimSpace(terminal) {
			return pane, nil
		}
	}
	return "", ErrSessionNotInTmux
}

func selectPermissionMode(ctx context.Context, target string, req ExecutePromptRequest, directory string) (isPlanCommandNeeded bool, err error) {
	switch {
	case req.IsPlanMode:
		err = switchPermissionMode(ctx, target, _planMode)
		if errors.Is(err, errModeUnavailable) {
			return true, nil
		}
		return false, err
	case req.IsDangerouslyByPassPermission:
		return false, replaceError(switchPermissionMode(ctx, target, _bypassMode), ErrBypassPermissionUnavailable)
	}
	err = switchPermissionMode(ctx, target, defaultPermissionMode(directory))
	if errors.Is(err, errModeUnavailable) {
		err = switchPermissionMode(ctx, target, _manualMode)
	}
	return false, err
}

func defaultPermissionMode(directory string) string {
	if mode, isKnown := _settingModes[claudeUtils.ReadDefaultPermissionMode(directory)]; isKnown {
		return mode
	}
	return _manualMode
}

func replaceError(err, replacement error) error {
	if errors.Is(err, errModeUnavailable) {
		return replacement
	}
	return err
}

func switchPermissionMode(ctx context.Context, target, wanted string) error {
	initial, err := readPermissionMode(ctx, target)
	if err != nil {
		return err
	}
	mode := initial
	for presses := 0; mode != wanted; presses++ {
		if presses == _maxModePresses || (presses > 0 && mode == initial) {
			return errModeUnavailable
		}
		if _, err = runTmux(ctx, "", "send-keys", "-t", target, "BTab"); err != nil {
			return err
		}
		if mode, err = readPermissionMode(ctx, target); err != nil {
			return err
		}
	}
	return nil
}

func readPermissionMode(ctx context.Context, target string) (string, error) {
	time.Sleep(_modeDelay)
	screen, err := runTmux(ctx, "", "capture-pane", "-p", "-t", target)
	if err != nil {
		return "", err
	}
	mode := findPermissionMode(screen)
	if mode == "" {
		return "", ErrClaudeNotReady
	}
	return mode, nil
}

func findPermissionMode(screen string) string {
	match := _modePattern.FindStringSubmatch(footerOf(screen))
	if match == nil {
		return ""
	}
	return strings.ReplaceAll(match[1], "’", "'")
}

func footerOf(screen string) string {
	lines := strings.Split(strings.TrimSpace(screen), "\n")
	return strings.Join(lines[max(0, len(lines)-_footerLines):], "\n")
}

func cleanPrompt(prompt string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, prompt))
}

func runTmux(ctx context.Context, stdin string, args ...string) (string, error) {
	return runCommand(ctx, stdin, "tmux", args...)
}

func runCommand(ctx context.Context, stdin, command string, args ...string) (string, error) {
	res, err := execUtils.ExecuteSingleCommand(ctx, execUtils.ExecuteSingleCommandRequest{
		Command: command,
		Args:    args,
		Stdin:   stdin,
	})
	if err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", command, args[0], err, strings.TrimSpace(res.ErrorResponse))
	}
	return res.OutputResponse, nil
}
