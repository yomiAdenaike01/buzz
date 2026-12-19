package game

import (
	"encoding/json"
)

type answer struct {
	PlayerId   string  `json:"player_id"`
	Answer     string  `json:"answer"`
	AnswerText *string `json:"answer_text"`
}

func (a answer) String() string {
	if a.Answer != "" {
		return a.Answer
	}
	if a.AnswerText != nil {
		return *a.AnswerText
	}
	return ""
}

func parseAnswer(raw string) (answer, error) {
	var a answer
	err := json.Unmarshal([]byte(raw), &a)
	return a, err
}

func allAnswersMatch(answers []answer) bool {
	if len(answers) < 2 {
		return false
	}
	first := answers[0].String()
	for _, a := range answers[1:] {
		if a.String() != first {
			return false
		}
	}
	return true
}
