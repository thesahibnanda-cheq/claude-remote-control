package receiverService

import (
	"fmt"
	"strings"
	"unicode"
)

const (
	_rememberedQuestions = 50
	_describedLines      = 5
)

func (s *service) rememberQuestion(question Question) {
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	if s.seen == nil || len(s.seen) >= _rememberedQuestions {
		s.seen = make(map[string]Question, _rememberedQuestions)
	}
	s.seen[question.ID] = question
}

func (s *service) rememberedQuestion(id string) (Question, bool) {
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	question, ok := s.seen[id]
	return question, ok
}

func describeQuestionChange(seen Question, isKnown bool, current GetQuestionResponse) string {
	if !current.IsWaiting {
		return "claude is not waiting for an answer"
	}
	if !isKnown {
		return "the phone's question was not read by this program, claude waits for: " + current.WaitingFor
	}
	before, after := strings.Split(seen.Text, "\n"), strings.Split(current.Question.Text, "\n")
	var changes []string
	changedLines := 0
	for i := 0; i < max(len(before), len(after)); i++ {
		old, new := lineAt(before, i), lineAt(after, i)
		if old == new {
			continue
		}
		changedLines++
		if changedLines <= _describedLines {
			changes = append(changes, fmt.Sprintf("line %d %q became %q", i+1, maskLetters(old), maskLetters(new)))
		}
	}
	if hidden := changedLines - _describedLines; hidden > 0 {
		changes = append(changes, fmt.Sprintf("%d more lines changed", hidden))
	}
	if len(seen.Options) != len(current.Question.Options) {
		changes = append(changes, fmt.Sprintf("options %d became %d", len(seen.Options), len(current.Question.Options)))
	} else {
		for i, option := range seen.Options {
			if option != current.Question.Options[i] {
				changes = append(changes, fmt.Sprintf("option %s %q became %q", option.Key, maskLetters(option.Label), maskLetters(current.Question.Options[i].Label)))
			}
		}
	}
	return strings.Join(changes, "; ")
}

func lineAt(lines []string, index int) string {
	if index < len(lines) {
		return lines[index]
	}
	return ""
}

func maskLetters(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsUpper(r):
			return 'A'
		case unicode.IsLetter(r):
			return 'a'
		}
		return r
	}, text)
}
