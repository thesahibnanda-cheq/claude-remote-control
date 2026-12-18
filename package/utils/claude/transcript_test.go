package claudeUtils

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

const (
	firstPrompt    = `{"type":"user","timestamp":"2026-12-17T10:00:00.100Z","origin":{"kind":"human"},"promptSource":"typed","message":{"role":"user","content":"first question"}}`
	firstAnswer    = `{"type":"assistant","timestamp":"2026-12-17T10:00:05.000Z","message":{"stop_reason":"end_turn","content":[{"type":"thinking","thinking":"hidden"},{"type":"text","text":"first answer"}]}}`
	secondPrompt   = `{"type":"user","timestamp":"2026-12-17T10:01:00.200Z","origin":{"kind":"human"},"message":{"role":"user","content":[{"type":"text","text":"second"},{"type":"image"},{"type":"text","text":"question"}]}}`
	progress       = `{"type":"assistant","timestamp":"2026-12-17T10:01:02.000Z","message":{"stop_reason":"tool_use","content":[{"type":"text","text":"Checking the file."}]}}`
	toolCall       = `{"type":"assistant","timestamp":"2026-12-17T10:01:03.000Z","message":{"stop_reason":"tool_use","content":[{"type":"tool_use","name":"Bash"}]}}`
	toolResult     = `{"type":"user","timestamp":"2026-12-17T10:01:04.000Z","message":{"role":"user","content":[{"type":"tool_result","content":"text inside a result"}]}}`
	secondAnswer   = `{"type":"assistant","timestamp":"2026-12-17T10:01:09.000Z","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"second answer"}]}}`
	turnEnd        = `{"type":"system","subtype":"turn_duration","timestamp":"2026-12-17T10:01:09.500Z"}`
	untimedEntry   = `{"type":"last-prompt","lastPrompt":"second question"}`
	metaEntry      = `{"type":"user","isMeta":true,"timestamp":"2026-12-17T10:01:05.000Z","message":{"role":"user","content":"injected"}}`
	sidechainEntry = `{"type":"assistant","isSidechain":true,"timestamp":"2026-12-17T10:01:05.000Z","message":{"stop_reason":"end_turn","content":[{"type":"text","text":"subagent text"}]}}`
	notification   = `{"type":"user","timestamp":"2026-12-17T10:01:06.000Z","origin":{"kind":"task-notification"},"promptSource":"system","message":{"role":"user","content":"<task-notification>done</task-notification>"}}`
	interrupted    = `{"type":"user","timestamp":"2026-12-17T10:01:07.000Z","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`
	planPrompt     = `{"type":"user","timestamp":"2026-12-17T10:02:00.000Z","message":{"role":"user","content":"<command-name>/plan</command-name>\n            <command-message>plan</command-message>\n            <command-args>multi line\nplan</command-args>"}}`
	planOutput     = `{"type":"user","timestamp":"2026-12-17T10:02:00.001Z","message":{"role":"user","content":"<local-command-stdout>Turned on plan mode</local-command-stdout>"}}`
	queuedPrompt   = `{"type":"attachment","timestamp":"2026-12-17T10:03:00.000Z","attachment":{"type":"queued_command","prompt":"queued question","origin":{"kind":"human"}}}`
	queuedNotice   = `{"type":"attachment","timestamp":"2026-12-17T10:03:01.000Z","attachment":{"type":"queued_command","prompt":"<task-notification>","origin":{"kind":"task-notification"}}}`
	compactSummary = `{"type":"user","isCompactSummary":true,"timestamp":"2026-12-17T10:01:08.000Z","message":{"role":"user","content":"This session is being continued from a previous conversation"}}`
	planWrite      = `{"type":"assistant","timestamp":"2026-12-17T10:01:02.500Z","message":{"stop_reason":"tool_use","content":[{"type":"tool_use","name":"Write","input":{"file_path":"/tmp/scratchpad/plan-for-review.md","content":"# Plan\n\n- step one"}}]}}`
	planWritten    = `{"type":"user","timestamp":"2026-12-17T10:01:03.500Z","toolUseResult":{"type":"create","filePath":"/tmp/scratchpad/plan-for-review.md","content":"# Plan\n\n- step one","originalFile":null},"message":{"role":"user","content":[{"type":"tool_result","content":"File created"}]}}`
	planEdited     = `{"type":"user","timestamp":"2026-12-17T10:01:04.500Z","toolUseResult":{"filePath":"/tmp/scratchpad/plan-for-review.md","oldString":"step one","newString":"step two","originalFile":null,"replaceAll":false},"message":{"role":"user","content":[{"type":"tool_result","content":"File updated"}]}}`
	otherWritten   = `{"type":"user","timestamp":"2026-12-17T10:01:04.600Z","toolUseResult":{"type":"create","filePath":"/tmp/notes.md","content":"private notes","originalFile":null},"message":{"role":"user","content":[{"type":"tool_result","content":"File created"}]}}`
	planRefused    = `{"type":"user","timestamp":"2026-12-17T10:01:03.500Z","toolUseResult":"Error: write refused","message":{"role":"user","content":[{"type":"tool_result","is_error":true,"content":"write refused"}]}}`
	plainOldPrompt = `{"type":"user","timestamp":"2026-11-20T10:00:00.000Z","message":{"role":"user","content":"older format question"}}`
)

func writeTranscript(t *testing.T, sessionID string, lines ...string) string {
	t.Helper()
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	path := filepath.Join(config, "projects", "-work", sessionID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create project folder: %v", err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	return path
}

func at(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatalf("parse time: %v", err)
	}
	return parsed
}

func TestReadLatestTurn(t *testing.T) {
	tests := []struct {
		name      string
		lines     []string
		prompt    string
		messages  []string
		midStep   bool
		lastEntry string
	}{
		{"finished turn", []string{firstPrompt, firstAnswer, secondPrompt, progress, toolCall, toolResult, secondAnswer, turnEnd, untimedEntry},
			"second\nquestion", []string{"Checking the file.", "second answer"}, false, "2026-12-17T10:01:09.5Z"},
		{"tool still running", []string{firstPrompt, firstAnswer, secondPrompt, progress, toolCall},
			"second\nquestion", []string{"Checking the file."}, true, "2026-12-17T10:01:03Z"},
		{"nothing written yet", []string{firstPrompt, firstAnswer, secondPrompt},
			"second\nquestion", nil, true, "2026-12-17T10:01:00.2Z"},
		{"internal entries are ignored", []string{secondPrompt, progress, metaEntry, sidechainEntry, notification, secondAnswer},
			"second\nquestion", []string{"Checking the file.", "second answer"}, false, "2026-12-17T10:01:09Z"},
		{"interrupted", []string{secondPrompt, toolCall, toolResult, interrupted},
			"second\nquestion", nil, true, "2026-12-17T10:01:07Z"},
		{"plan prompt", []string{firstPrompt, firstAnswer, planPrompt, planOutput},
			"/plan multi line\nplan", nil, true, "2026-12-17T10:02:00.001Z"},
		{"prompt queued during a turn", []string{secondPrompt, progress, queuedPrompt, queuedNotice, firstAnswer},
			"queued question", []string{"first answer"}, false, "2026-12-17T10:00:05Z"},
		{"summary of a long chat is not a prompt", []string{secondPrompt, progress, compactSummary, secondAnswer},
			"second\nquestion", []string{"Checking the file.", "second answer"}, false, "2026-12-17T10:01:09Z"},
		{"plan saved for review", []string{secondPrompt, progress, planWrite, planWritten, otherWritten, secondAnswer},
			"second\nquestion", []string{"Checking the file.", "# Plan\n\n- step one", "second answer"}, false, "2026-12-17T10:01:09Z"},
		{"plan edited in the same turn", []string{secondPrompt, planWrite, planWritten, progress, planEdited, secondAnswer},
			"second\nquestion", []string{"Checking the file.", "# Plan\n\n- step two", "second answer"}, false, "2026-12-17T10:01:09Z"},
		{"plan edited in a later turn", []string{firstPrompt, planWrite, planWritten, firstAnswer, secondPrompt, planEdited, secondAnswer},
			"second\nquestion", []string{"# Plan\n\n- step two", "second answer"}, false, "2026-12-17T10:01:09Z"},
		{"plan that was not saved", []string{secondPrompt, planWrite, planRefused, secondAnswer},
			"second\nquestion", []string{"second answer"}, false, "2026-12-17T10:01:09Z"},
		{"edit of a plan that was never seen", []string{secondPrompt, planEdited, secondAnswer},
			"second\nquestion", []string{"second answer"}, false, "2026-12-17T10:01:09Z"},
		{"older format", []string{plainOldPrompt, firstAnswer}, "older format question", []string{"first answer"}, false, "2026-12-17T10:00:05Z"},
		{"broken lines are skipped", []string{`{"type":"assis`, firstPrompt, `not json`, firstAnswer, `{"type":"assistant","mess`}, "first question", []string{"first answer"}, false, "2026-12-17T10:00:05Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeTranscript(t, "session", tt.lines...)
			got, err := ReadLatestTurn("session")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Prompt != tt.prompt {
				t.Errorf("got prompt %q, want %q", got.Prompt, tt.prompt)
			}
			if !reflect.DeepEqual(got.Messages, tt.messages) {
				t.Errorf("got messages %q, want %q", got.Messages, tt.messages)
			}
			if got.IsMidStep != tt.midStep {
				t.Errorf("got mid step %v, want %v", got.IsMidStep, tt.midStep)
			}
			if !got.LastEntryAt.Equal(at(t, tt.lastEntry)) {
				t.Errorf("got last entry %v, want %v", got.LastEntryAt, tt.lastEntry)
			}
		})
	}
}

func TestReadChat(t *testing.T) {
	large := strings.Replace(toolResult, "text inside a result", strings.Repeat("x", 3<<20), 1)
	writeTranscript(t, "session",
		firstPrompt, firstAnswer, `not json`, secondPrompt, progress, toolCall, large, metaEntry, sidechainEntry, notification,
		compactSummary, secondAnswer, turnEnd, planPrompt, planOutput, interrupted, queuedPrompt, queuedNotice, untimedEntry)
	got, err := ReadChat("session")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []ChatMessage{
		{Role: RoleUser, Text: "first question", SentAt: at(t, "2026-12-17T10:00:00.1Z")},
		{Role: RoleClaude, Text: "first answer", SentAt: at(t, "2026-12-17T10:00:05Z")},
		{Role: RoleUser, Text: "second\nquestion", SentAt: at(t, "2026-12-17T10:01:00.2Z")},
		{Role: RoleClaude, Text: "Checking the file.", SentAt: at(t, "2026-12-17T10:01:02Z")},
		{Role: RoleClaude, Text: "second answer", SentAt: at(t, "2026-12-17T10:01:09Z")},
		{Role: RoleUser, Text: "/plan multi line\nplan", SentAt: at(t, "2026-12-17T10:02:00Z")},
		{Role: RoleUser, Text: "queued question", SentAt: at(t, "2026-12-17T10:03:00Z")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestReadChat_PlanSavedForReview(t *testing.T) {
	editedWithOriginal := strings.Replace(planEdited, `"originalFile":null`, `"originalFile":"# Own plan\n\n- step one, then step one"`, 1)
	editedEverywhere := strings.Replace(editedWithOriginal, `"replaceAll":false`, `"replaceAll":true`, 1)
	tests := []struct {
		name  string
		lines []string
		texts []string
	}{
		{"shown once when edited in the same turn", []string{firstPrompt, planWrite, planWritten, progress, planEdited, firstAnswer},
			[]string{"first question", "Checking the file.", "# Plan\n\n- step two", "first answer"}},
		{"each turn keeps its own version", []string{firstPrompt, planWrite, planWritten, firstAnswer, secondPrompt, planEdited, secondAnswer},
			[]string{"first question", "# Plan\n\n- step one", "first answer", "second\nquestion", "# Plan\n\n- step two", "second answer"}},
		{"edited by the user before", []string{firstPrompt, planWritten, secondPrompt, editedWithOriginal},
			[]string{"first question", "# Plan\n\n- step one", "second\nquestion", "# Own plan\n\n- step two, then step one"}},
		{"every match replaced", []string{firstPrompt, editedEverywhere},
			[]string{"first question", "# Own plan\n\n- step two, then step two"}},
		{"other files stay hidden", []string{firstPrompt, otherWritten, firstAnswer}, []string{"first question", "first answer"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writeTranscript(t, "session", tt.lines...)
			messages, err := ReadChat("session")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var texts []string
			for _, message := range messages {
				texts = append(texts, message.Text)
				if strings.Contains(message.Text, "plan") && message.Role != RoleClaude {
					t.Errorf("got role %q for the plan, want %q", message.Role, RoleClaude)
				}
				if isPlan := strings.HasPrefix(message.Text, "# "); message.IsPlan != isPlan {
					t.Errorf("message %q: got plan %v, want %v", message.Text, message.IsPlan, isPlan)
				}
			}
			if !reflect.DeepEqual(texts, tt.texts) {
				t.Errorf("got  %q\nwant %q", texts, tt.texts)
			}
		})
	}
}

func TestReadLatestTurn_PlanWrittenFarBeforeItsEdit(t *testing.T) {
	large := strings.Replace(toolResult, "text inside a result", strings.Repeat("x", 3<<20), 1)
	writeTranscript(t, "session", firstPrompt, planWrite, planWritten, large, firstAnswer, secondPrompt, planEdited, secondAnswer)
	got, err := ReadLatestTurn("session")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{"# Plan\n\n- step two", "second answer"}; !reflect.DeepEqual(got.Messages, want) {
		t.Errorf("got messages %q, want %q", got.Messages, want)
	}
}

func TestReadChat_PastedTextIsShownPlain(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"whole message pasted", "<pasted_content id=\"5567\">\nComments on the plan:\n\n1. On one\n</pasted_content id=\"5567\">", "Comments on the plan:\n\n1. On one"},
		{"typed words with a paste", "Plan: \n\n<pasted_content id=\"08ab\">\nline one\nline two\n</pasted_content id=\"08ab\">", "Plan: \n\nline one\nline two"},
		{"two pastes", "<pasted_content id=\"a1\">\nfirst\n</pasted_content id=\"a1\"> and <pasted_content id=\"b2\">\nsecond\n</pasted_content id=\"b2\">", "first and second"},
		{"unmatched tag stays", "<pasted_content id=\"a1\">\nopen only", "<pasted_content id=\"a1\">\nopen only"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			content, err := jsonUtils.FromObjectToString(tt.content)
			if err != nil {
				t.Fatalf("encode content: %v", err)
			}
			writeTranscript(t, "session", `{"type":"user","timestamp":"2026-12-18T10:00:00.000Z","origin":{"kind":"human"},"message":{"role":"user","content":`+content+`}}`)
			chat, err := ReadChat("session")
			if err != nil || len(chat) != 1 {
				t.Fatalf("got %+v, %v, want one message", chat, err)
			}
			if chat[0].Text != tt.want {
				t.Errorf("got %q, want %q", chat[0].Text, tt.want)
			}
			turn, err := ReadLatestTurn("session")
			if err != nil || turn.Prompt != tt.want {
				t.Errorf("latest turn: got %q, %v, want %q", turn.Prompt, err, tt.want)
			}
		})
	}
}

func TestReadChat_LastLineWithoutNewline(t *testing.T) {
	path := writeTranscript(t, "session", firstPrompt)
	if err := os.WriteFile(path, []byte(firstPrompt+"\n"+firstAnswer), 0o600); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	if got, err := ReadChat("session"); err != nil || len(got) != 2 {
		t.Errorf("got %+v, %v, want 2 messages", got, err)
	}
}

func TestReadChat_NotFound(t *testing.T) {
	writeTranscript(t, "session", firstPrompt)
	if got, err := ReadChat("*"); !errors.Is(err, ErrTranscriptNotFound) {
		t.Errorf("got %+v, %v, want %v", got, err, ErrTranscriptNotFound)
	}
}

func TestReadLatestTurn_PromptFarFromTheEnd(t *testing.T) {
	large := strings.Replace(toolResult, "text inside a result", strings.Repeat("x", 3<<20), 1)
	writeTranscript(t, "session", firstPrompt, firstAnswer, secondPrompt, progress, large, secondAnswer)
	got, err := ReadLatestTurn("session")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{"Checking the file.", "second answer"}; got.Prompt != "second\nquestion" || !reflect.DeepEqual(got.Messages, want) {
		t.Errorf("got prompt %q and messages %q", got.Prompt, got.Messages)
	}
	if !got.PromptedAt.Equal(at(t, "2026-12-17T10:01:00.2Z")) {
		t.Errorf("got prompt time %v", got.PromptedAt)
	}
}

func TestReadLatestTurn_NotFound(t *testing.T) {
	writeTranscript(t, "session", firstPrompt)
	for _, sessionID := range []string{"", "other", "*", "sess?on", "../-work/session"} {
		if got, err := ReadLatestTurn(sessionID); !errors.Is(err, ErrTranscriptNotFound) {
			t.Errorf("%q: got %+v, %v, want %v", sessionID, got, err, ErrTranscriptNotFound)
		}
	}
}

func TestReadLatestTurn_DefaultFolderAndNoPrompt(t *testing.T) {
	home := filepath.Dir(filepath.Dir(filepath.Dir(writeTranscript(t, "session", turnEnd))))
	if err := os.Rename(filepath.Join(home, "projects"), filepath.Join(home, "moved")); err != nil {
		t.Fatalf("move projects: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatalf("create config folder: %v", err)
	}
	if err := os.Rename(filepath.Join(home, "moved"), filepath.Join(home, ".claude", "projects")); err != nil {
		t.Fatalf("move projects: %v", err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("HOME", home)
	got, err := ReadLatestTurn("session")
	if err != nil || got.Prompt != "" || len(got.Messages) != 0 {
		t.Errorf("got %+v, %v, want an empty turn", got, err)
	}
}

func TestHasTranscript(t *testing.T) {
	writeTranscript(t, "session", firstPrompt)
	if !HasTranscript("session") {
		t.Error("saved session: got false, want true")
	}
	if HasTranscript("other") || HasTranscript("*") {
		t.Error("unknown session: got true, want false")
	}
}
