package claudeHookSettings

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

const (
	_programName        = "ai_hooks"
	_agentArguments     = "-agent claude"
	_hookTimeoutSeconds = 10
	_backupTimeLayout   = "20060102-150405"
	_newFileMode        = fs.FileMode(0o644)
	_directoryMode      = fs.FileMode(0o755)
	_safePathCharacters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./-+@%:,"
)

var (
	ErrInvalidSettings = errors.New("claude settings are not in the expected shape")

	_events = []string{"SessionStart", "SessionEnd"}
)

type Editor struct {
	Path string
	Now  func() time.Time
}

func NewEditor(path string) Editor {
	return Editor{Path: path, Now: time.Now}
}

func (e Editor) Install(program string) (bool, error) {
	command := shellQuote(program) + " " + _agentArguments
	return e.edit(func(settings map[string]any) error {
		hooks, err := hooksOf(settings)
		if err != nil {
			return err
		}
		for _, event := range _events {
			groups, err := withoutAIHooks(hooks[event], program)
			if err != nil {
				return err
			}
			hooks[event] = append(groups, map[string]any{
				"hooks": []any{map[string]any{"type": "command", "command": command, "timeout": _hookTimeoutSeconds}},
			})
		}
		settings["hooks"] = hooks
		return nil
	})
}

func (e Editor) Uninstall(program string) (bool, error) {
	return e.edit(func(settings map[string]any) error {
		if _, ok := settings["hooks"]; !ok {
			return nil
		}
		hooks, err := hooksOf(settings)
		if err != nil {
			return err
		}
		for _, event := range _events {
			if _, ok := hooks[event]; !ok {
				continue
			}
			groups, err := withoutAIHooks(hooks[event], program)
			if err != nil {
				return err
			}
			if len(groups) == 0 {
				delete(hooks, event)
				continue
			}
			hooks[event] = groups
		}
		if len(hooks) == 0 {
			delete(settings, "hooks")
		}
		return nil
	})
}

func (e Editor) edit(change func(settings map[string]any) error) (bool, error) {
	path, err := resolvedPath(e.Path)
	if err != nil {
		return false, err
	}
	original, exists, err := readFile(path)
	if err != nil {
		return false, err
	}
	settings, err := parse(original)
	if err != nil {
		return false, fmt.Errorf("%w: %s: %v", ErrInvalidSettings, path, err)
	}
	before, err := jsonUtils.FromObjectToIndentedString(settings)
	if err != nil {
		return false, fmt.Errorf("%w: %s: %v", ErrInvalidSettings, path, err)
	}
	if err := change(settings); err != nil {
		return false, fmt.Errorf("%w: %s: %v", ErrInvalidSettings, path, err)
	}
	after, err := jsonUtils.FromObjectToIndentedString(settings)
	if err != nil {
		return false, fmt.Errorf("encode %s: %w", path, err)
	}
	if after == before {
		return false, nil
	}
	if !exists && len(settings) == 0 {
		return false, nil
	}
	mode := _newFileMode
	if exists {
		info, err := os.Stat(path)
		if err != nil {
			return false, fmt.Errorf("read %s: %w", path, err)
		}
		mode = info.Mode().Perm()
		if err := writeAtomically(path+".backup-"+e.Now().Format(_backupTimeLayout), original, mode); err != nil {
			return false, fmt.Errorf("back up %s: %w", path, err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), _directoryMode); err != nil {
		return false, fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if err := writeAtomically(path, []byte(after+"\n"), mode); err != nil {
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	return true, nil
}

func resolvedPath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", path, err)
	}
	return resolved, nil
}

func readFile(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	return data, true, nil
}

func parse(data []byte) (map[string]any, error) {
	if strings.TrimSpace(string(data)) == "" {
		return map[string]any{}, nil
	}
	settings, err := jsonUtils.FromStringToObjectKeepingNumbers[map[string]any](string(data))
	if err != nil {
		return nil, err
	}
	if settings == nil {
		return map[string]any{}, nil
	}
	return settings, nil
}

func hooksOf(settings map[string]any) (map[string]any, error) {
	value, ok := settings["hooks"]
	if !ok || value == nil {
		return map[string]any{}, nil
	}
	hooks, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New(`"hooks" is not an object`)
	}
	return hooks, nil
}

func withoutAIHooks(value any, program string) ([]any, error) {
	if value == nil {
		return []any{}, nil
	}
	groups, ok := value.([]any)
	if !ok {
		return nil, errors.New("a hook event is not a list")
	}
	kept := make([]any, 0, len(groups))
	for _, item := range groups {
		group, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("a hook group is not an object")
		}
		entries, ok := group["hooks"].([]any)
		if !ok {
			return nil, errors.New(`a hook group has no "hooks" list`)
		}
		keptEntries := make([]any, 0, len(entries))
		for _, item := range entries {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, errors.New("a hook is not an object")
			}
			command, _ := entry["command"].(string)
			if !isAIHooksCommand(command) && !runsProgram(command, program) {
				keptEntries = append(keptEntries, entry)
			}
		}
		if len(keptEntries) == 0 {
			continue
		}
		group["hooks"] = keptEntries
		kept = append(kept, group)
	}
	return kept, nil
}

func isAIHooksCommand(command string) bool {
	program, ok := programOf(command)
	return ok && filepath.Base(program) == _programName
}

func runsProgram(command, program string) bool {
	found, ok := programOf(command)
	return ok && program != "" && found == program
}

func programOf(command string) (string, bool) {
	trimmed := strings.TrimSpace(command)
	if !strings.HasSuffix(trimmed, " "+_agentArguments) {
		return "", false
	}
	program := strings.TrimSpace(strings.TrimSuffix(trimmed, _agentArguments))
	if unquoted, ok := shellUnquote(program); ok {
		return unquoted, true
	}
	if program == "" || strings.ContainsAny(program, " \t'\"") {
		return "", false
	}
	return program, true
}

func shellQuote(text string) string {
	if text != "" && strings.Trim(text, _safePathCharacters) == "" {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

func shellUnquote(text string) (string, bool) {
	if !strings.HasPrefix(text, "'") || !strings.HasSuffix(text, "'") || len(text) < 2 {
		return "", false
	}
	parts := strings.Split(text[1:len(text)-1], `'\''`)
	for _, part := range parts {
		if strings.Contains(part, "'") {
			return "", false
		}
	}
	return strings.Join(parts, "'"), true
}

func writeAtomically(path string, data []byte, mode fs.FileMode) (err error) {
	pending, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".pending-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = pending.Close()
			_ = os.Remove(pending.Name())
		}
	}()
	if _, err = pending.Write(data); err != nil {
		return err
	}
	if err = pending.Chmod(mode); err != nil {
		return err
	}
	if err = pending.Sync(); err != nil {
		return err
	}
	if err = pending.Close(); err != nil {
		return err
	}
	return os.Rename(pending.Name(), path)
}
