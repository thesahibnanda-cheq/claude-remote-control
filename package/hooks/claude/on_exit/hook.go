package claudeOnExitHook

import (
	"context"
	"errors"
	"fmt"
	"os"

	claudeAIHooksCommon "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude/common"
	claudeSessionStore "github.com/thesahibnanda-cheq/claude-remote-control/package/hooks/claude/sessionstore"
)

func init() {
	if err := claudeAIHooksCommon.RegisterHooks(claudeAIHooksCommon.OnExitHook, claudeAIHooksCommon.Hook{Function: onExit}); err != nil {
		panic(err)
	}
}

func onExit(ctx context.Context, stdin map[string]interface{}, _ ...string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("on-exit hook panicked: %v", r)
		}
	}()

	sessionID, err := claudeAIHooksCommon.SessionID(stdin)
	if err != nil {
		return fmt.Errorf("on-exit hook: %w", err)
	}

	transcriptPath := claudeAIHooksCommon.StringField(stdin, "transcript_path")
	noteErr := WriteExitNote(os.Getenv(ExitNoteFileVariable), sessionID, transcriptPath)

	dir, err := claudeAIHooksCommon.GetPath()
	if err != nil {
		return errors.Join(noteErr, fmt.Errorf("on-exit hook: resolve claude dir: %w", err))
	}

	return errors.Join(noteErr, claudeSessionStore.New(dir).End(ctx, sessionID,
		transcriptPath,
		claudeAIHooksCommon.StringField(stdin, "cwd"),
	))
}
