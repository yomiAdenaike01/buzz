package store

import (
	_ "embed"
	"encoding/json"

	"github.com/yomiAdenaike01/buzz-core/internals/question"
)

//go:embed questions_by_category.json
var questionsByCategoryJSON []byte

// LoadDeck returns the built-in question bank, grouped by category.
func LoadDeck() (map[string][]question.Question, error) {
	var inputsByCat map[string][]question.Input
	if err := json.Unmarshal(questionsByCategoryJSON, &inputsByCat); err != nil {
		return nil, err
	}
	questionsByCat := make(map[string][]question.Question, len(inputsByCat))
	for category, inputs := range inputsByCat {
		for i := range inputs {
			inputs[i].Category = category
		}
		questionsByCat[category] = question.NewList(inputs)
	}
	return questionsByCat, nil
}
