package receiverService

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
)

func startupScreen(answerPath string) string {
	screen := strings.Join([]string{
		" Settings Error", "", " /work/.claude/settings.json", "  └ Invalid or malformed JSON", "",
		" ❯ 1. Fix with Claude", "   2. Exit and fix manually", "   3. Continue without these settings", "", " enter to confirm · esc to cancel",
	}, `\r\n`)
	return "printf '\\033[2J\\033[H" + screen + "'\nstty raw -echo\nanswer=$(dd bs=1 count=1 2>/dev/null)\nprintf %s \"$answer\" > '" + answerPath + "'"
}

func TestStartupScreen_ShownAndAnsweredBeforeClaudeIsListed(t *testing.T) {
	ctx := context.Background()
	answerPath := filepath.Join(t.TempDir(), "answer")
	install := installResumableClaude(t, "manual mode on", startupScreen(answerPath), nil, claudeUtils.OldSession{SessionID: testSessionID, Directory: realDirectory(t)})
	opener := &service{openTimeout: time.Second}

	if _, err := opener.OpenSession(ctx, OpenSessionRequest{SessionID: testSessionID}); !errors.Is(err, ErrClaudeNotReady) {
		t.Fatalf("open: got error %v, want %v", err, ErrClaudeNotReady)
	}
	if _, err := opener.ExecutePrompt(ctx, ExecutePromptRequest{SessionID: testSessionID, Prompt: "too early"}); !errors.Is(err, ErrClaudeNotReady) {
		t.Errorf("prompt during the startup screen: got error %v, want %v", err, ErrClaudeNotReady)
	}
	if _, err := NewService().GetQuestion(ctx, GetQuestionRequest{SessionID: testSessionID}); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("a chat this program did not open: got error %v, want %v", err, ErrSessionNotFound)
	}

	question, err := opener.GetQuestion(ctx, GetQuestionRequest{SessionID: testSessionID})
	if err != nil {
		t.Fatalf("read the startup screen: %v", err)
	}
	labels := make([]string, 0, len(question.Question.Options))
	for _, option := range question.Question.Options {
		labels = append(labels, option.Label)
	}
	if !question.IsWaiting || question.WaitingFor != _startupScreen || !strings.HasPrefix(question.Question.Text, "Settings Error") ||
		!reflect.DeepEqual(labels, []string{"Fix with Claude", "Exit and fix manually", "Continue without these settings"}) {
		t.Fatalf("got %+v, want the startup screen as a question", question)
	}
	if err := opener.AnswerQuestion(ctx, AnswerQuestionRequest{SessionID: testSessionID, QuestionID: question.Question.ID, Key: "3"}); err != nil {
		t.Fatalf("answer: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		current, err := opener.GetQuestion(ctx, GetQuestionRequest{SessionID: testSessionID})
		if err == nil && !current.IsWaiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("still on the startup screen: %+v, %v", current, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if answer, _ := os.ReadFile(answerPath); string(answer) != "3" {
		t.Errorf("the startup screen got %q, want %q", answer, "3")
	}
	if _, err := opener.ExecutePrompt(ctx, ExecutePromptRequest{SessionID: testSessionID, Prompt: "hello"}); err != nil {
		t.Fatalf("prompt after the startup screen: %v", err)
	}
	if input := readInput(t, install.inputPath); !strings.HasSuffix(input, "\x1b[200~hello\x1b[201~\r") {
		t.Errorf("got input %q, want the prompt", input)
	}
}

func TestIsStartupQuestion(t *testing.T) {
	tests := []struct {
		name   string
		screen string
		want   bool
	}{
		{"numbered choices", "Settings Error\n ❯ 1. Fix with Claude\n   2. Exit\n\n enter to confirm · esc to cancel", true},
		{"choices without numbers", "Is this a project you trust?\n ❯ No, exit\n   Yes, I trust this folder\n enter to confirm · esc to cancel", true},
		{"loading screen", " ▐▛███▜▌   Claude Code v2.1.352\n▝▜█████▛▘  Opus 5.5\n", false},
		{"blank screen", "\n\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isStartupQuestion(tt.screen, parseQuestion(tt.screen)); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestOpenSession_StopsWaitingAtStartupScreen(t *testing.T) {
	installResumableClaude(t, "manual mode on", startupScreen(filepath.Join(t.TempDir(), "answer")), nil, claudeUtils.OldSession{SessionID: testSessionID, Directory: realDirectory(t)})
	patient := &service{openTimeout: 20 * time.Second}
	started := time.Now()
	got, err := patient.OpenSession(context.Background(), OpenSessionRequest{SessionID: testSessionID})
	if !errors.Is(err, ErrClaudeNotReady) {
		t.Fatalf("got error %v, want %v", err, ErrClaudeNotReady)
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("open took %v, want it to stop waiting once the startup screen shows", took)
	}
	if !strings.Contains(got.Response, "Settings Error") {
		t.Errorf("got screen %q, want the startup screen", got.Response)
	}
}
