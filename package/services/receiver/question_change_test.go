package receiverService

import "testing"

func TestDescribeQuestionChange(t *testing.T) {
	seen := Question{
		ID:      "before",
		Text:    "Bash command\nRunning… 12s\n\nDo you want to proceed?",
		Options: []QuestionOption{{Key: "1", Label: "Yes"}, {Key: "2", Label: "No"}},
	}
	tests := []struct {
		name    string
		seen    Question
		isKnown bool
		current GetQuestionResponse
		want    string
	}{
		{"claude stopped waiting", seen, true, GetQuestionResponse{IsWaiting: false}, "claude is not waiting for an answer"},
		{"question never shown here", Question{}, false, GetQuestionResponse{IsWaiting: true, WaitingFor: "permission prompt"}, "the phone's question was not read by this program, claude waits for: permission prompt"},
		{"a line changed", seen, true, GetQuestionResponse{IsWaiting: true, Question: Question{
			Text:    "Bash command\nRunning… 13s\n\nDo you want to proceed?",
			Options: seen.Options,
		}}, `line 2 "Aaaaaaa… 12a" became "Aaaaaaa… 13a"`},
		{"lines and options changed", seen, true, GetQuestionResponse{IsWaiting: true, Question: Question{
			Text:    "Bash command\nRunning… 12s\n\nDo you want to proceed?\nExtra",
			Options: []QuestionOption{{Key: "1", Label: "Yes"}},
		}}, `line 5 "" became "Aaaaa"; options 2 became 1`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := describeQuestionChange(tt.seen, tt.isKnown, tt.current); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestDescribeQuestionChange_ShowsAtMostFiveLines(t *testing.T) {
	seen := Question{Text: "1\n2\n3\n4\n5\n6\n7"}
	current := GetQuestionResponse{IsWaiting: true, Question: Question{Text: "a\nb\nc\nd\ne\nf\ng"}}
	want := `line 1 "1" became "a"; line 2 "2" became "a"; line 3 "3" became "a"; line 4 "4" became "a"; line 5 "5" became "a"; 2 more lines changed`
	if got := describeQuestionChange(seen, true, current); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestRememberQuestion_KeepsRecentQuestions(t *testing.T) {
	s := &service{}
	for i := 0; i < _rememberedQuestions+5; i++ {
		s.rememberQuestion(Question{ID: string(rune('A' + i))})
	}
	if _, ok := s.rememberedQuestion(string(rune('A' + _rememberedQuestions + 4))); !ok {
		t.Error("the newest question was forgotten")
	}
	if len(s.seen) > _rememberedQuestions {
		t.Errorf("got %d remembered questions, want at most %d", len(s.seen), _rememberedQuestions)
	}
}
