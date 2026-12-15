package config

import "encoding/json"

type QuestionType string

const (
	QuestionTypeAction         QuestionType = "action"
	QuestionTypeVote           QuestionType = "vote"
	QuestionTypeWouldYouRather QuestionType = "would_you_rather"
	QuestionTypeAITA           QuestionType = "aita"
	QuestionTypeGuessMyAnswer  QuestionType = "guess_my_answer"
)

const (
	DefaultMinPlayers = 2
	VoteMinPlayers    = 3
)

// questionTypesByCategory is used to backfill questionType for data that
// predates the field (e.g. a previously saved posts.json).
var questionTypesByCategory = map[string]QuestionType{
	"Do It or Drink":   QuestionTypeAction,
	"Most Likely To":   QuestionTypeVote,
	"Would You Rather": QuestionTypeWouldYouRather,
	"AITA":             QuestionTypeAITA,
	"Guess My Answer":  QuestionTypeGuessMyAnswer,
}

type Question interface {
	GetId() string
	GetText() string
	GetCategory() string
	GetMetadata() string
	GetQuestionType() QuestionType
	GetMinPlayers() int
	IsRare() bool
	CanVote() bool
	CanPlayWith(playerCount int) bool
}

type QuestionInput struct {
	Id           string       `json:"id"`
	Text         string       `json:"text"`
	Category     string       `json:"category"`
	Metadata     string       `json:"metadata"`
	QuestionType QuestionType `json:"questionType"`
	MinPlayers   int          `json:"minPlayers"`
	Rare         bool         `json:"rare"`
}

type question struct {
	data QuestionInput
}

func NewQuestion(input QuestionInput) Question {
	if input.QuestionType == "" {
		input.QuestionType = questionTypesByCategory[input.Category]
	}
	if input.MinPlayers < DefaultMinPlayers {
		input.MinPlayers = DefaultMinPlayers
	}
	if input.QuestionType == QuestionTypeVote && input.MinPlayers < VoteMinPlayers {
		input.MinPlayers = VoteMinPlayers
	}
	return &question{data: input}
}

func ParseQuestions(data []byte) ([]Question, error) {
	var inputs []QuestionInput
	if err := json.Unmarshal(data, &inputs); err != nil {
		return nil, err
	}
	return newQuestions(inputs), nil
}

func newQuestions(inputs []QuestionInput) []Question {
	questions := make([]Question, 0, len(inputs))
	for _, input := range inputs {
		questions = append(questions, NewQuestion(input))
	}
	return questions
}

func (q *question) GetId() string                 { return q.data.Id }
func (q *question) GetText() string               { return q.data.Text }
func (q *question) GetCategory() string           { return q.data.Category }
func (q *question) GetMetadata() string           { return q.data.Metadata }
func (q *question) GetQuestionType() QuestionType { return q.data.QuestionType }
func (q *question) GetMinPlayers() int            { return q.data.MinPlayers }
func (q *question) IsRare() bool                  { return q.data.Rare }

func (q *question) CanVote() bool {
	return q.data.QuestionType == QuestionTypeVote
}

func (q *question) CanPlayWith(playerCount int) bool {
	return playerCount >= q.data.MinPlayers
}

func (q *question) MarshalJSON() ([]byte, error) {
	return json.Marshal(q.data)
}
