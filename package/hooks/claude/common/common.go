package claudeAIHooksCommon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var (
	hookMu          sync.Mutex        = sync.Mutex{}
	registeredHooks map[hookName]Hook = make(map[hookName]Hook)

	claudePathOnce sync.Once
	claudePathDir  string
	claudePathErr  error
)

type (
	hookName string
)

func (h hookName) isValid() bool {
	switch h {
	case OnExitHook, OnStartHook:
		return true
	default:
		return false
	}
}

const (
	claudePath = ".claude"

	OnExitHook  hookName = "OnExitHook"
	OnStartHook hookName = "OnStartHook"
)

type Hook struct {
	Function func(ctx context.Context, stdin map[string]interface{}, args ...string) error
}

func GetPath() (string, error) {
	claudePathOnce.Do(func() {
		userHomeDirectory, err := os.UserHomeDir()
		if err != nil {
			claudePathErr = err
			return
		}
		claudePathDir = filepath.Join(append(filepath.SplitList(userHomeDirectory), claudePath)...)
	})
	if claudePathErr != nil {
		return "", claudePathErr
	}
	return claudePathDir, nil
}

func RegisterHooks(hook hookName, h Hook) error {
	hookMu.Lock()
	defer hookMu.Unlock()
	if _, exists := registeredHooks[hook]; exists {
		return fmt.Errorf("hook %s already registered", hook)
	}
	registeredHooks[hook] = h
	return nil
}

func GetHooks(str string) (Hook, bool) {

	if !hookName(str).isValid() {
		return Hook{}, false
	}

	hookMu.Lock()
	defer hookMu.Unlock()
	h, exists := registeredHooks[hookName(str)]
	return h, exists
}

func SessionID(stdin map[string]interface{}) (string, error) {
	sessionID, _ := stdin["session_id"].(string)
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return "", errors.New("stdin has no session_id string")
	}
	return sessionID, nil
}

func StringField(stdin map[string]interface{}, key string) string {
	value, _ := stdin[key].(string)
	return strings.TrimSpace(value)
}
