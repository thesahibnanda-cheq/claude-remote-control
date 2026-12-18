package claudeUtils

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	execUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/exec"
	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

const _aiHooksName = "ai_hooks"

var _executable = os.Executable

type LiveSession struct {
	PID             int    `json:"pid"`
	SessionID       string `json:"sessionId"`
	Name            string `json:"name"`
	Directory       string `json:"cwd"`
	Kind            string `json:"kind"`
	Status          string `json:"status"`
	WaitingFor      string `json:"waitingFor"`
	StartedAtMillis int64  `json:"startedAt"`
}

type OldSession struct {
	SessionID string    `json:"id"`
	Title     string    `json:"title"`
	Directory string    `json:"cwd"`
	EndedAt   time.Time `json:"ended_at"`
}

func ListLiveSessions(ctx context.Context) ([]LiveSession, error) {
	return listFromCommand[LiveSession](ctx, "claude", "agents", "--json")
}

func ListOldSessions(ctx context.Context) ([]OldSession, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home folder: %w", err)
	}
	return listFromCommand[OldSession](ctx, aiHooksProgram(home), "-agent", "claude", "--oldSession", "--json")
}

func aiHooksProgram(home string) string {
	if program, err := _executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(program); err == nil {
			program = resolved
		}
		beside := filepath.Join(filepath.Dir(program), _aiHooksName)
		if info, err := os.Stat(beside); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return beside
		}
	}
	return filepath.Join(home, "ai_hooks", "bin", _aiHooksName)
}

func listFromCommand[T any](ctx context.Context, command string, args ...string) ([]T, error) {
	res, err := execUtils.ExecuteSingleCommand(ctx, execUtils.ExecuteSingleCommandRequest{Command: command, Args: args})
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w: %s", command, strings.Join(args, " "), err, strings.TrimSpace(res.ErrorResponse))
	}
	sessions, err := jsonUtils.FromStringToObject[[]T](res.OutputResponse)
	if err != nil {
		return nil, fmt.Errorf("read output of %s %s: %w", command, strings.Join(args, " "), err)
	}
	return sessions, nil
}
