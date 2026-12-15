package game

import (
	"encoding/json"
	"slices"
)

// vote is the SUBMIT_VOTE payload. It is stored on the question as an answer
// whose Answer is the candidate's player id.
type vote struct {
	VoterID   string `json:"voter_id"`
	Candidate string `json:"candidate"`
}

func parseVote(raw string) (vote, error) {
	var v vote
	err := json.Unmarshal([]byte(raw), &v)
	return v, err
}

type VotingResult struct {
	WinnerId      string         `json:"winner"`
	VotesByPlayer map[string]int `json:"votes"`
	TiedPlayers   []string       `json:"tied"`
}

func tallyVotes(answers []answer) VotingResult {
	result := VotingResult{VotesByPlayer: make(map[string]int, len(answers))}
	maxVotes := 0
	for _, a := range answers {
		candidate := a.String()
		if candidate == "" {
			continue
		}
		result.VotesByPlayer[candidate]++
		maxVotes = max(maxVotes, result.VotesByPlayer[candidate])
	}

	var leaders []string
	for candidate, count := range result.VotesByPlayer {
		if count == maxVotes {
			leaders = append(leaders, candidate)
		}
	}
	slices.Sort(leaders)

	switch len(leaders) {
	case 0:
	case 1:
		result.WinnerId = leaders[0]
	default:
		result.TiedPlayers = leaders
	}
	return result
}
