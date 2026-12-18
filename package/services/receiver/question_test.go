package receiverService

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	claudeUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/claude"
)

const (
	rule       = "────────────────────────────────────────"
	dashedRule = "╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌"
)

var permissionScreen = strings.Join([]string{
	"❯ earlier prompt", "  1. a list in an answer", "", rule, " Bash command", " Create file", "", dashedRule, " touch /work/ran-1", dashedRule, "",
	" Do you want to proceed?", " ❯ 1. Yes", "   2. Yes, and always allow access to /work from this project", "      (shift+tab)", "   3. No", "", " tab to amend · esc to cancel", "", "",
}, "\n")

func TestParseQuestion(t *testing.T) {
	tests := []struct {
		name   string
		screen string
		want   Question
	}{
		{"permission", permissionScreen, Question{
			Text: "Bash command\nCreate file\n\ntouch /work/ran-1\n\nDo you want to proceed?",
			Options: []QuestionOption{
				{Key: "1", Label: "Yes"},
				{Key: "2", Label: "Yes, and always allow access to /work from this project", Detail: "(shift+tab)"},
				{Key: "3", Label: "No"},
			},
		}},
		{"choice with free text", strings.Join([]string{
			rule, "  Ask · Database", "  Which database should we use?", "    1. Postgres", "       Relational", "  ❯ 2. Redis", "       In memory", "    3. Type something else", "  ↑/↓ to navigate · enter to select · esc to cancel",
		}, "\n"), Question{
			Text:    "Ask · Database\nWhich database should we use?",
			Options: []QuestionOption{{Key: "1", Label: "Postgres", Detail: "Relational"}, {Key: "2", Label: "Redis", Detail: "In memory"}},
		}},
		{"multiple choice", strings.Join([]string{
			rule, "  Ask  Features ✔   Color   Submit", "  Which features do you want?", "  ❯ 1. [✔] Login", "           Accounts", "    2. [ ] Search", "           Find things", "    3. [ ] Type something else", "       Next", "  ↑/↓ to navigate · ←/→ to switch · space to toggle · esc to cancel",
		}, "\n"), Question{
			Text:    "Ask  Features ✔   Color   Submit\nWhich features do you want?",
			Options: []QuestionOption{{Key: "1", Label: "[✔] Login", Detail: "Accounts"}, {Key: "2", Label: "[ ] Search", Detail: "Find things"}},
		}},
		{"plan approval", strings.Join([]string{
			rule, "  Old question?", "  ❯ 1. Old option", "", "❯ /plan fix it", "▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔▔", "   Ready to code?", "   Here is Claude's plan:", "", "  " + dashedRule, "   1. Read the file", "   2. Fix the bug", "  " + dashedRule, "", "  " + rule,
			"   Would you like to proceed?", "", "   ❯ 1. Yes, and use auto mode", "     2. Yes, manually approve edits", "     3. Tell Claude what to change", "        shift+tab to approve with this feedback", "", "   ctrl+g to edit in Vim · esc to cancel",
		}, "\n"), Question{
			Text:    "Ready to code?\nHere is Claude's plan:\n\n1. Read the file\n2. Fix the bug\n\nWould you like to proceed?",
			Options: []QuestionOption{{Key: "1", Label: "Yes, and use auto mode"}, {Key: "2", Label: "Yes, manually approve edits"}},
		}},
		{"without numbers", strings.Join([]string{
			"banner", rule, "  Make auto mode your default permission mode?", "  ❯ Yes, set auto mode", "    No, keep manual mode", "  enter to confirm · esc to decline",
		}, "\n"), Question{
			Text: "Make auto mode your default permission mode?\n❯ Yes, set auto mode\n  No, keep manual mode\nenter to confirm · esc to decline",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseQuestion(tt.screen)
			if got.ID == "" {
				t.Error("got no question id")
			}
			got.ID = ""
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestParseQuestion_ID(t *testing.T) {
	original := parseQuestion(permissionScreen).ID
	moved := strings.Replace(strings.Replace(permissionScreen, " ❯ 1. Yes", "   1. Yes", 1), "   3. No", " ❯ 3. No", 1)
	if got := parseQuestion(moved).ID; got != original {
		t.Error("moving the selection changed the question id")
	}
	if got := parseQuestion(strings.Replace(permissionScreen, "ran-1", "ran-2", 1)).ID; got == original {
		t.Error("a different command kept the same question id")
	}
}

func startQuestion(t *testing.T, name, screen, status string) string {
	t.Helper()
	path := startRecorder(t, name, strings.ReplaceAll(screen, "\n", "\r\n"))
	listSessions(t, claudeUtils.LiveSession{PID: panePID(t, name), SessionID: testSessionID, Status: status, WaitingFor: "permission prompt"})
	return path
}

func TestQuestion_ReadAndAnswer(t *testing.T) {
	path := startQuestion(t, "receiver-question", permissionScreen, "waiting")
	service := NewService()
	question, err := service.GetQuestion(context.Background(), GetQuestionRequest{SessionID: testSessionID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !question.IsWaiting || question.WaitingFor != "permission prompt" || len(question.Question.Options) != 3 {
		t.Fatalf("got %+v, want the permission question", question)
	}

	answer := func(id, key string) error {
		return service.AnswerQuestion(context.Background(), AnswerQuestionRequest{SessionID: testSessionID, QuestionID: id, Key: key})
	}
	if err := answer("another question", "1"); !errors.Is(err, ErrQuestionChanged) {
		t.Errorf("stale question: got error %v, want %v", err, ErrQuestionChanged)
	}
	for _, key := range []string{"", "rm", "0", "10", "C-c", "y"} {
		if err := answer(question.Question.ID, key); !errors.Is(err, ErrKeyNotAllowed) {
			t.Errorf("key %q: got error %v, want %v", key, err, ErrKeyNotAllowed)
		}
	}
	for _, key := range []string{"down", "enter", "escape", "3"} {
		if err := answer(question.Question.ID, key); err != nil {
			t.Errorf("key %q: unexpected error: %v", key, err)
		}
	}
	if got, want := readInput(t, path), "\x1b[B\r\x1b3"; got != want {
		t.Errorf("got input %q, want %q", got, want)
	}
}

func TestQuestion_LongTextThatScrolledAway(t *testing.T) {
	lines := []string{rule, " Here is the plan:"}
	for i := 1; i <= 100; i++ {
		lines = append(lines, fmt.Sprintf(" step %d", i))
	}
	lines = append(lines, " Would you like to proceed?", " ❯ 1. Yes", "   2. No", "")
	startQuestion(t, "receiver-question", strings.Join(lines, "\n"), "waiting")
	got, err := NewService().GetQuestion(context.Background(), GetQuestionRequest{SessionID: testSessionID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if text := got.Question.Text; !strings.HasPrefix(text, "Here is the plan:\nstep 1\n") || !strings.HasSuffix(text, "step 100\nWould you like to proceed?") || len(got.Question.Options) != 2 {
		t.Errorf("got %+v, want the whole plan", got.Question)
	}
}

func TestQuestion_ShowsTheWholePlanFile(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	if err := os.MkdirAll(filepath.Join(config, "plans"), 0o700); err != nil {
		t.Fatalf("create plans folder: %v", err)
	}
	if err := os.WriteFile(filepath.Join(config, "plans", "calm-river.md"), []byte("# Plan\n\n1. Everything\n"), 0o600); err != nil {
		t.Fatalf("write plan: %v", err)
	}
	screen := func(file string) string {
		return strings.Join([]string{
			rule, " Here is the plan:", "", " 1. Every   ↓", "", " Would you like to proceed?", "", " ❯ 1. Yes", "   2. No", "", " ctrl+g to edit in Vim · " + file + " · esc to cancel", "",
		}, "\n")
	}
	tests := []struct{ name, file, plan, text string }{
		{"saved plan", "~/.claude/plans/calm-river.md", "# Plan\n\n1. Everything", "Would you like to proceed?"},
		{"missing plan", "~/.claude/plans/other.md", "", "Here is the plan:\n\n1. Every   ↓\n\nWould you like to proceed?"},
		{"another file", "~/.claude/plans/../settings.md", "", "Here is the plan:\n\n1. Every   ↓\n\nWould you like to proceed?"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			startQuestion(t, "receiver-question", screen(tt.file), "waiting")
			got, err := NewService().GetQuestion(context.Background(), GetQuestionRequest{SessionID: testSessionID})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Question.Plan != tt.plan || got.Question.Text != tt.text || len(got.Question.Options) != 2 {
				t.Errorf("got %+v", got.Question)
			}
			if err := NewService().AnswerQuestion(context.Background(), AnswerQuestionRequest{SessionID: testSessionID, QuestionID: got.Question.ID, Key: "1"}); err != nil {
				t.Errorf("answer: unexpected error: %v", err)
			}
		})
	}
}

func TestQuestion_NothingIsAsked(t *testing.T) {
	path := startQuestion(t, "receiver-question", "manual mode on", "idle")
	got, err := NewService().GetQuestion(context.Background(), GetQuestionRequest{SessionID: testSessionID})
	if err != nil || got.IsWaiting || got.Question.ID != "" {
		t.Errorf("got %+v, %v, want no question", got, err)
	}
	err = NewService().AnswerQuestion(context.Background(), AnswerQuestionRequest{SessionID: testSessionID, Key: "1"})
	if !errors.Is(err, ErrQuestionChanged) {
		t.Errorf("got error %v, want %v", err, ErrQuestionChanged)
	}
	if input := readInput(t, path); input != "" {
		t.Errorf("got input %q, want none", input)
	}
}

func TestQuestion_DialogIsNotDrawnYet(t *testing.T) {
	path := startQuestion(t, "receiver-question", "manual mode on", "waiting")
	got, err := NewService().GetQuestion(context.Background(), GetQuestionRequest{SessionID: testSessionID})
	if err != nil || got.IsWaiting || got.Question.ID != "" {
		t.Errorf("got %+v, %v, want no question yet", got, err)
	}
	if err := NewService().AnswerQuestion(context.Background(), AnswerQuestionRequest{SessionID: testSessionID, Key: "enter"}); !errors.Is(err, ErrQuestionChanged) {
		t.Errorf("got error %v, want %v", err, ErrQuestionChanged)
	}
	if input := readInput(t, path); input != "" {
		t.Errorf("got input %q, want none", input)
	}
}

func TestQuestion_UnreachableSession(t *testing.T) {
	listSessions(t, claudeUtils.LiveSession{PID: os.Getpid(), SessionID: otherSessionID, Status: "waiting"})
	if _, err := NewService().GetQuestion(context.Background(), GetQuestionRequest{SessionID: testSessionID}); !errors.Is(err, ErrSessionNotFound) {
		t.Errorf("got error %v, want %v", err, ErrSessionNotFound)
	}
}
