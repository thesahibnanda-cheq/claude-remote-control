package claudeAIHooks

import (
	"context"
	"fmt"
	"io"
	"strings"

	claudeAIHooksCommon "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude/common"
	claudeOldSessions "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude/old_sessions"
	_ "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude/on_exit"
	_ "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude/on_start"
)

var hookAliases = map[string]string{
	"onexit":     string(claudeAIHooksCommon.OnExitHook),
	"onexithook": string(claudeAIHooksCommon.OnExitHook),
	"sessionend": string(claudeAIHooksCommon.OnExitHook),

	"onstart":      string(claudeAIHooksCommon.OnStartHook),
	"onstarthook":  string(claudeAIHooksCommon.OnStartHook),
	"sessionstart": string(claudeAIHooksCommon.OnStartHook),
}

func ResolveHookName(name string) string {
	if resolved, ok := hookAliases[strings.ToLower(strings.TrimSpace(name))]; ok {
		return resolved
	}
	return name
}

func Execute(ctx context.Context, hookName string, input map[string]interface{}, args ...string) error {
	resolved := ResolveHookName(hookName)
	h, exists := claudeAIHooksCommon.GetHooks(resolved)
	if !exists {
		return fmt.Errorf("claude hook %q is not registered", hookName)
	}
	return h.Function(ctx, input, args...)
}

func OldSessions(ctx context.Context, asJSON bool, stdout, stderr io.Writer) error {
	dir, err := claudeAIHooksCommon.GetPath()
	if err != nil {
		return fmt.Errorf("resolve claude dir: %w", err)
	}
	if asJSON {
		return claudeOldSessions.RunJSON(ctx, dir, stdout)
	}
	return claudeOldSessions.Run(ctx, dir, stdout, stderr)
}
