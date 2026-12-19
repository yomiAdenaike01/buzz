package question

import "encoding/json"

type Type string

const (
	TypeAction         Type = "action"
	TypeVote           Type = "vote"
	TypeWouldYouRather Type = "would_you_rather"
	TypeAITA           Type = "aita"
	TypeGuessMyAnswer  Type = "guess_my_answer"
)

const (
	DefaultMinPlayers = 2
	VoteMinPlayers    = 3
)

var typesByCategory = map[string]Type{
	"Do It or Drink":   TypeAction,
	"Most Likely To":   TypeVote,
	"Would You Rather": TypeWouldYouRather,
	"AITA":             TypeAITA,
	"Guess My Answer":  TypeGuessMyAnswer,
}

type Question interface {
	GetId() string
	GetText() string
	GetCategory() string
	GetMetadata() string
	GetQuestionType() Type
	GetMinPlayers() int
	IsRare() bool
	CanVote() bool
	CanPlayWith(playerCount int) bool
}

type Input struct {
	Id           string `json:"id"`
	Text         string `json:"text"`
	Category     string `json:"category"`
	Metadata     string `json:"metadata"`
	QuestionType Type   `json:"questionType"`
	MinPlayers   int    `json:"minPlayers"`
	Rare         bool   `json:"rare"`
}

type question struct {
	data Input
}

func New(input Input) Question {
	if input.QuestionType == "" {
		input.QuestionType = typesByCategory[input.Category]
	}
	if input.MinPlayers < DefaultMinPlayers {
		input.MinPlayers = DefaultMinPlayers
	}
	if input.QuestionType == TypeVote && input.MinPlayers < VoteMinPlayers {
		input.MinPlayers = VoteMinPlayers
	}
	return &question{data: input}
}

// NewList builds a Question for each input.
func NewList(inputs []Input) []Question {
	questions := make([]Question, 0, len(inputs))
	for _, input := range inputs {
		questions = append(questions, New(input))
	}
	return questions
}

// ParseList decodes a JSON array of Inputs into Questions.
func ParseList(data []byte) ([]Question, error) {
	var inputs []Input
	if err := json.Unmarshal(data, &inputs); err != nil {
		return nil, err
	}
	return NewList(inputs), nil
}

func (q *question) GetId() string         { return q.data.Id }
func (q *question) GetText() string       { return q.data.Text }
func (q *question) GetCategory() string   { return q.data.Category }
func (q *question) GetMetadata() string   { return q.data.Metadata }
func (q *question) GetQuestionType() Type { return q.data.QuestionType }
func (q *question) GetMinPlayers() int    { return q.data.MinPlayers }
func (q *question) IsRare() bool          { return q.data.Rare }

func (q *question) CanVote() bool {
	return q.data.QuestionType == TypeVote
}

func (q *question) CanPlayWith(playerCount int) bool {
	return playerCount >= q.data.MinPlayers
}

func (q *question) MarshalJSON() ([]byte, error) {
	return json.Marshal(q.data)
}
