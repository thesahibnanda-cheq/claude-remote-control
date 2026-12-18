package claudeUtils

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	jsonUtils "github.com/thesahibnanda-cheq/claude-remote-control/package/utils/json"
)

const (
	_firstWindowBytes = 256 << 10
	_windowGrowth     = 8
	_interruptPrefix  = "[Request interrupted"
)

var (
	ErrTranscriptNotFound = errors.New("no saved conversation found for this claude session")
	ErrPlanNotFound       = errors.New("no saved plan has this name")
)

var (
	_sessionIDPattern = regexp.MustCompile(`^[0-9A-Za-z_-]+$`)
	_pastedPattern    = regexp.MustCompile(`(?s)<pasted_content id="([^"]*)">\n?(.*?)\n?</pasted_content id="([^"]*)">`)
	_commandPattern   = regexp.MustCompile(`(?s)^\s*<command-name>(.*?)</command-name>(?:.*?<command-args>(.*?)</command-args>)?`)
)

type Turn struct {
	Prompt      string
	PromptedAt  time.Time
	Messages    []string
	IsMidStep   bool
	LastEntryAt time.Time
}

type Role string

const (
	RoleUser   Role = "user"
	RoleClaude Role = "claude"
)

type ChatMessage struct {
	Role   Role
	Text   string
	SentAt time.Time
	IsPlan bool
}

type transcriptOrigin struct {
	Kind string `json:"kind"`
}

type transcriptEntry struct {
	Type             string            `json:"type"`
	Timestamp        time.Time         `json:"timestamp"`
	IsMeta           bool              `json:"isMeta"`
	IsCompactSummary bool              `json:"isCompactSummary"`
	IsSidechain      bool              `json:"isSidechain"`
	Origin           *transcriptOrigin `json:"origin"`
	ToolUseResult    any               `json:"toolUseResult"`
	Message          struct {
		Content    any    `json:"content"`
		StopReason string `json:"stop_reason"`
	} `json:"message"`
	Attachment struct {
		Type   string            `json:"type"`
		Prompt any               `json:"prompt"`
		Origin *transcriptOrigin `json:"origin"`
	} `json:"attachment"`
}

func ReadLatestTurn(sessionID string) (Turn, error) {
	path, err := findTranscript(sessionID)
	if err != nil {
		return Turn{}, err
	}
	file, err := os.Open(path)
	if err != nil {
		return Turn{}, fmt.Errorf("open conversation: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return Turn{}, fmt.Errorf("read conversation size: %w", err)
	}

	for window := int64(_firstWindowBytes); ; window *= _windowGrowth {
		start := max(0, info.Size()-window)
		data, err := io.ReadAll(io.NewSectionReader(file, start, info.Size()-start))
		if err != nil {
			return Turn{}, fmt.Errorf("read conversation: %w", err)
		}
		turn, found := parseLatestTurn(string(data))
		if found || start == 0 {
			return turn, nil
		}
	}
}

func ReadChat(sessionID string) ([]ChatMessage, error) {
	path, err := findTranscript(sessionID)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open conversation: %w", err)
	}
	defer file.Close()

	var messages []ChatMessage
	var plan reviewPlan
	planIndex := -1
	reader := bufio.NewReaderSize(file, _firstWindowBytes)
	for {
		line, readErr := reader.ReadString('\n')
		if entry, err := jsonUtils.FromStringToObject[transcriptEntry](line); err == nil {
			if text, ok := plan.apply(entry); ok {
				if planIndex >= 0 {
					messages = slices.Delete(messages, planIndex, planIndex+1)
				}
				planIndex = len(messages)
				messages = append(messages, ChatMessage{Role: RoleClaude, Text: text, SentAt: entry.Timestamp, IsPlan: true})
			} else if message, ok := entry.chatMessage(); ok {
				if message.Role == RoleUser {
					planIndex = -1
				}
				messages = append(messages, message)
			}
		}
		if errors.Is(readErr, io.EOF) {
			return messages, nil
		}
		if readErr != nil {
			return nil, fmt.Errorf("read conversation: %w", readErr)
		}
	}
}

func (e transcriptEntry) chatMessage() (ChatMessage, bool) {
	if prompt, ok := e.humanPrompt(); ok {
		return ChatMessage{Role: RoleUser, Text: prompt, SentAt: e.Timestamp}, true
	}
	text, ok := e.claudeText()
	return ChatMessage{Role: RoleClaude, Text: text, SentAt: e.Timestamp}, ok && text != ""
}

func ReadPlan(name string) (string, error) {
	if !_sessionIDPattern.MatchString(name) {
		return "", ErrPlanNotFound
	}
	config, err := configDirectory()
	if err != nil {
		return "", err
	}
	content, err := os.ReadFile(filepath.Join(config, "plans", name+".md"))
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrPlanNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read plan: %w", err)
	}
	return strings.TrimSpace(string(content)), nil
}

func configDirectory() (string, error) {
	if config := os.Getenv("CLAUDE_CONFIG_DIR"); config != "" {
		return config, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home folder: %w", err)
	}
	return filepath.Join(home, ".claude"), nil
}

func HasTranscript(sessionID string) bool {
	_, err := findTranscript(sessionID)
	return err == nil
}

func findTranscript(sessionID string) (string, error) {
	if !_sessionIDPattern.MatchString(sessionID) {
		return "", ErrTranscriptNotFound
	}
	config, err := configDirectory()
	if err != nil {
		return "", err
	}
	matches, err := filepath.Glob(filepath.Join(config, "projects", "*", sessionID+".jsonl"))
	if err != nil {
		return "", fmt.Errorf("find conversation: %w", err)
	}
	if len(matches) == 0 {
		return "", ErrTranscriptNotFound
	}
	return matches[0], nil
}

func parseLatestTurn(data string) (turn Turn, found bool) {
	var plan reviewPlan
	planIndex := -1
	for _, line := range strings.Split(data, "\n") {
		entry, err := jsonUtils.FromStringToObject[transcriptEntry](line)
		if err != nil {
			continue
		}
		if prompt, ok := entry.humanPrompt(); ok {
			turn = Turn{Prompt: prompt, PromptedAt: entry.Timestamp, IsMidStep: true}
			found = true
			planIndex = -1
			plan.isEditUnknown = false
		} else if text, ok := plan.apply(entry); ok {
			if planIndex >= 0 {
				turn.Messages = slices.Delete(turn.Messages, planIndex, planIndex+1)
			}
			planIndex = len(turn.Messages)
			turn.Messages = append(turn.Messages, text)
		} else if text, ok := entry.claudeText(); ok {
			turn.IsMidStep = entry.Message.StopReason == "" || entry.Message.StopReason == "tool_use"
			if text != "" {
				turn.Messages = append(turn.Messages, text)
			}
		}
		if !entry.Timestamp.IsZero() {
			turn.LastEntryAt = entry.Timestamp
		}
	}
	return turn, found && !plan.isEditUnknown
}

func (e transcriptEntry) humanPrompt() (string, bool) {
	if e.IsMeta || e.IsSidechain || e.IsCompactSummary {
		return "", false
	}
	if e.Type == "attachment" {
		isHuman := e.Attachment.Type == "queued_command" && e.Attachment.Origin != nil && e.Attachment.Origin.Kind == "human"
		return withoutPasteTags(textOf(e.Attachment.Prompt)), isHuman
	}
	if e.Type != "user" {
		return "", false
	}
	text := withoutPasteTags(textOf(e.Message.Content))
	if text == "" {
		return "", false
	}
	if e.Origin != nil {
		return text, e.Origin.Kind == "human"
	}
	if command := _commandPattern.FindStringSubmatch(text); command != nil {
		return strings.TrimSpace(command[1] + " " + command[2]), true
	}
	isInternal := strings.HasPrefix(text, "<") || strings.HasPrefix(text, _interruptPrefix)
	return text, !isInternal
}

func (e transcriptEntry) claudeText() (string, bool) {
	if e.Type != "assistant" || e.IsSidechain {
		return "", false
	}
	return textOf(e.Message.Content), true
}

func textOf(content any) string {
	if text, ok := content.(string); ok {
		return strings.TrimSpace(text)
	}
	blocks, _ := content.([]any)
	var texts []string
	for _, item := range blocks {
		block, _ := item.(map[string]any)
		if text, ok := block["text"].(string); ok && block["type"] == "text" && strings.TrimSpace(text) != "" {
			texts = append(texts, strings.TrimSpace(text))
		}
	}
	return strings.Join(texts, "\n")
}

func withoutPasteTags(text string) string {
	return _pastedPattern.ReplaceAllStringFunc(text, func(block string) string {
		match := _pastedPattern.FindStringSubmatch(block)
		if match[1] != match[3] {
			return block
		}
		return match[2]
	})
}
