package claudeUtils

import (
	"path/filepath"
	"strings"
)

const _reviewPlanFileName = "plan-for-review.md"

type reviewPlan struct {
	content       string
	isKnown       bool
	isEditUnknown bool
}

func (p *reviewPlan) apply(entry transcriptEntry) (string, bool) {
	result, _ := entry.ToolUseResult.(map[string]any)
	path, _ := result["filePath"].(string)
	if entry.Type != "user" || entry.IsSidechain || filepath.Base(path) != _reviewPlanFileName {
		return "", false
	}
	if content, ok := result["content"].(string); ok {
		p.content, p.isKnown = content, true
		return p.text()
	}
	oldText, hasOldText := result["oldString"].(string)
	newText, hasNewText := result["newString"].(string)
	if !hasOldText || !hasNewText {
		return "", false
	}
	if original, ok := result["originalFile"].(string); ok {
		p.content, p.isKnown = original, true
	}
	if !p.isKnown {
		p.isEditUnknown = true
		return "", false
	}
	replacements := 1
	if isEveryMatch, _ := result["replaceAll"].(bool); isEveryMatch {
		replacements = -1
	}
	p.content = strings.Replace(p.content, oldText, newText, replacements)
	return p.text()
}

func (p *reviewPlan) text() (string, bool) {
	text := strings.TrimSpace(p.content)
	return text, text != ""
}
