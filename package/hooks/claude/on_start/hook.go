package claudeOnStartHook

import (
	"context"
	"fmt"

	claudeAIHooksCommon "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude/common"
	claudeSessionStore "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude/sessionstore"
)

func init() {
	if err := claudeAIHooksCommon.RegisterHooks(claudeAIHooksCommon.OnStartHook, claudeAIHooksCommon.Hook{Function: onStart}); err != nil {
		panic(err)
	}
}

func onStart(ctx context.Context, stdin map[string]interface{}, _ ...string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("on-start hook panicked: %v", r)
		}
	}()

	sessionID, err := claudeAIHooksCommon.SessionID(stdin)
	if err != nil {
		return fmt.Errorf("on-start hook: %w", err)
	}

	dir, err := claudeAIHooksCommon.GetPath()
	if err != nil {
		return fmt.Errorf("on-start hook: resolve claude dir: %w", err)
	}

	pid := claudeSessionStore.ClaudePID(ctx)
	procStart, _ := claudeSessionStore.ProcessStart(ctx, pid)

	return claudeSessionStore.New(dir).Start(ctx, sessionID, claudeSessionStore.Running{
		PID:            pid,
		ProcStart:      procStart,
		TranscriptPath: claudeAIHooksCommon.StringField(stdin, "transcript_path"),
		CWD:            claudeAIHooksCommon.StringField(stdin, "cwd"),
	})
}
