package receiverService

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
)

const (
	_tmuxNamePrefix = "claude-"
	_openTimeout    = 30 * time.Second
	_screenWidth    = "200"
	_screenHeight   = "50"
)

type OpenSessionRequest struct {
	SessionID                        string
	AllowDangerouslyByPassPermission bool
}

type OpenSessionResponse struct {
	TmuxSession   string
	IsAlreadyOpen bool
	Response      string
}

func (s *service) OpenSession(ctx context.Context, req OpenSessionRequest) (res OpenSessionResponse, err error) {
	if req.SessionID == "" {
		return res, ErrSessionIDRequired
	}
	s.openMu.Lock()
	defer s.openMu.Unlock()
	return s.openSession(ctx, req, "")
}

func (s *service) openSession(ctx context.Context, req OpenSessionRequest, directory string) (res OpenSessionResponse, err error) {
	pane, _, err := findPane(ctx, req.SessionID)
	if err == nil {
		name, err := runTmux(ctx, "", "display-message", "-p", "-t", pane, "#{session_name}")
		if err != nil {
			return res, err
		}
		res.TmuxSession, res.IsAlreadyOpen = strings.TrimSpace(name), true
		s.rememberOpened(res.TmuxSession, req.SessionID, false)
		res.Response, err = runTmux(ctx, "", "capture-pane", "-p", "-t", pane)
		return res, err
	}
	if !errors.Is(err, ErrSessionNotFound) {
		return res, err
	}

	name, isStarting, err := pickTmuxName(ctx, req.SessionID)
	if err != nil {
		return res, err
	}
	if !isStarting {
		if directory == "" {
			if directory, err = findOldDirectory(ctx, req.SessionID); err != nil {
				return res, err
			}
		}
		if err = startSavedSession(ctx, name, directory, req); err != nil {
			return res, err
		}
		s.rememberOpened(name, req.SessionID, true)
	}
	res.TmuxSession = name
	res.Response, err = s.waitUntilReady(ctx, name, req.SessionID)
	return res, err
}

func pickTmuxName(ctx context.Context, sessionID string) (name string, isStarting bool, err error) {
	owners, err := listTmuxOwners(ctx)
	if err != nil {
		return "", false, err
	}
	base := _tmuxNamePrefix + sessionID
	name = base
	for suffix := 2; ; suffix++ {
		if !hasTmuxSession(ctx, name) {
			return name, false, nil
		}
		if owners[name] == "" {
			return name, true, nil
		}
		name = fmt.Sprintf("%s-%d", base, suffix)
	}
}

func startSavedSession(ctx context.Context, name, directory string, req OpenSessionRequest) error {
	claude, err := exec.LookPath("claude")
	if err != nil {
		return fmt.Errorf("find claude: %w", err)
	}
	args := []string{"new-session", "-d", "-s", name, "-c", directory, "-x", _screenWidth, "-y", _screenHeight, claude, "--resume", req.SessionID}
	if req.AllowDangerouslyByPassPermission {
		args = append(args, "--allow-dangerously-skip-permissions")
	}
	_, err = runTmux(ctx, "", args...)
	return err
}

func findOldDirectory(ctx context.Context, sessionID string) (string, error) {
	sessions, err := claudeUtils.ListOldSessions(ctx)
	if err != nil {
		return "", err
	}
	for _, session := range sessions {
		if session.SessionID == sessionID {
			return session.Directory, checkDirectory(session.Directory)
		}
	}
	return "", ErrOldSessionNotFound
}

func checkDirectory(directory string) error {
	if info, err := os.Stat(directory); err != nil || !info.IsDir() {
		return fmt.Errorf("%w: %q", ErrDirectoryNotFound, directory)
	}
	return nil
}

func (s *service) waitUntilReady(ctx context.Context, name, sessionID string) (string, error) {
	target := "=" + name + ":"
	deadline := time.Now().Add(s.openTimeout)
	for {
		_, modeErr := readPermissionMode(ctx, target)
		screen, err := runTmux(ctx, "", "capture-pane", "-p", "-t", target)
		if err != nil {
			return "", fmt.Errorf("%w: it closed while opening", ErrClaudeNotRunning)
		}
		_, _, findErr := findPane(ctx, sessionID)
		if modeErr == nil && findErr == nil {
			return screen, nil
		}
		if modeErr != nil && errors.Is(findErr, ErrSessionNotFound) && isStartupQuestion(screen, parseQuestion(screen)) {
			return screen, ErrClaudeNotReady
		}
		if err := ctx.Err(); err != nil {
			return screen, err
		}
		if time.Now().After(deadline) {
			return screen, ErrClaudeNotReady
		}
	}
}
