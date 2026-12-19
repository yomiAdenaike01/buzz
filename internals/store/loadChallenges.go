package store

import (
	"crypto/rand"
	"errors"
	"math/big"

	"github.com/yomiAdenaike01/buzz-core/internals/question"
)

// sampleQuestions picks up to maxQuestions/2 random questions per category for the default deck.
func sampleQuestions(questionsByCat map[string][]question.Question) ([]question.Question, error) {
	maxQuestions := 80
	questionSet := make([]question.Question, 0, maxQuestions)
	seenQuestions := make(map[string]struct{}, maxQuestions)
	for _, questionsList := range questionsByCat {
		if len(questionsList) == 0 {
			continue
		}
		for range maxQuestions / 2 {
			r, err := rand.Int(rand.Reader, big.NewInt(int64(len(questionsList))))
			if err != nil {
				return nil, err
			}

			currentQuestion := questionsList[r.Int64()]
			if _, ok := seenQuestions[currentQuestion.GetId()]; ok {
				continue
			}
			questionSet = append(questionSet, currentQuestion)
			seenQuestions[currentQuestion.GetId()] = struct{}{}
		}
	}
	if len(questionSet) == 0 {
		return nil, errors.New("no questions loaded")
	}
	return questionSet, nil
}
