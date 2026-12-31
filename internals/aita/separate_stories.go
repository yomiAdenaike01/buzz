package aita

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
)

var storySchema = map[string]any{
	"type": "json_schema",
	"json_schema": map[string]any{
		"name":   "stories",
		"strict": true,
		"schema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"stories": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"title": map[string]any{"type": "string"},
							"start": map[string]any{"type": "integer"},
							"end":   map[string]any{"type": "integer"},
						},
						"required":             []string{"title", "start", "end"},
						"additionalProperties": false,
					},
				},
			},
			"required":             []string{"stories"},
			"additionalProperties": false,
		},
	},
}

const splitPrompt = `This is a transcript of a video that reads out one or more Reddit stories.
Each sentence is numbered. Find every separate story.

- A new story starts when the narrator, people and situation all change.
- Updates, edits, and comments and replies about a story belong to that story.
- Skip intros, outros, adverts and requests to subscribe.
- There may be only one story.

Return only JSON:
{"stories": [{"title": "...", "start": 0, "end": 141}]}`

var cleaner = strings.NewReplacer("<|speaker:0|>", "",
	"[serious]", "", "[normal]", "", "[emphasis]", "", "[pause]", "",
	"\n", " ",
	". ", ".\n", "? ", "?\n", "! ", "!\n")

func parseStories(data []byte) (storiesResponse, error) {
	var s storiesResponse
	var response chatResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return s, err
	}
	if len(response.Choices) == 0 {
		return s, errors.New("choices were empty")
	}
	if err := json.Unmarshal([]byte(response.Choices[0].Message.Content), &s); err != nil {
		return s, err
	}
	if len(s.Stories) == 0 {
		return s, errors.New("no stories found")
	}
	return s, nil
}

func (o *openrouter) separateRequest(ctx context.Context, cacheDir string, contents string) (storiesResponse, error) {
	var s storiesResponse
	body, err := json.Marshal(map[string]any{
		"model": "z-ai/glm-5.3:free",
		"messages": []map[string]string{
			{"role": "system", "content": splitPrompt},
			{"role": "user", "content": contents},
		},
		"response_format": storySchema,
	})
	if err != nil {
		return s, err
	}
	data, err := cached(cacheDir, body, func() ([]byte, error) {
		data, err := o.send(ctx, openrouterRequest{
			path:        "/chat/completions",
			contentType: "application/json",
			body:        body,
			timeout:     time.Minute * 10,
		})
		if err != nil {
			return nil, err
		}
		if _, err := parseStories(data); err != nil {
			return nil, err
		}
		return data, nil
	})
	if err != nil {
		return s, err
	}
	return parseStories(data)
}

func (o *openrouter) splitIntoStories(ctx context.Context, cacheDir string, txt string) (storiesResponse, error) {
	slog.Debug("separating stories")

	lines := strings.Split(cleaner.Replace(txt), "\n")
	var b strings.Builder
	for index, line := range lines {
		fmt.Fprintf(&b, "%d: %s \n", index, line)
	}
	s, err := o.separateRequest(ctx, cacheDir, b.String())
	if err != nil {
		slog.Error("failed to separate stories", slog.Any("err", err))
		return s, err
	}

	all := s.Stories
	s.Stories = s.Stories[:0]
	for _, story := range all {
		if story.Start < 0 || story.End >= len(lines) || story.End < story.Start || story.Title == "" {
			continue
		}
		story.Contents = strings.Join(lines[story.Start:story.End+1], " ")
		story.Id = uuid.NewSHA1(uuid.NameSpaceOID, []byte(story.Contents)).String()
		s.Stories = append(s.Stories, story)

	}
	slog.Debug("completed separating stories", slog.Int("count", len(s.Stories)))
	return s, nil
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

type story struct {
	Id       string `json:"id"`
	Title    string `json:"title"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
	Contents string `json:"contents"`
	path     string
}

type insertDbStory struct {
	story
	ContentsUrl string `json:"contents_url"`
	MediaUrl    string `json:"media_url"`
	VideoId     string `json:"video_id"`
}

type storiesResponse struct {
	Stories []story `json:"stories"`
}

type dbStory struct {
	Id        string  `db:"id"`
	Contents  string  `db:"contents"`
	Title     string  `db:"title"`
	Mediapath *string `db:"media_url" json:"media_url"`
}

type serviceStory struct {
	Id       string  `json:"id" db:"id"`
	Title    string  `json:"title" db:"title"`
	Contents string  `json:"contents" db:"contents"`
	MediaUrl *string `json:"media_url" db:"media_url"`
}
