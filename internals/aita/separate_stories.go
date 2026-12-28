package aita

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

type modelErr struct {
	Error struct {
		Message  string `json:"message"`
		Code     int    `json:"code"`
		Metadata struct {
			RemedyHint     string `json:"remedy_hint"`
			RetryInSeconds int    `json:"retry_after_seconds"`
		} `json:"metadata"`
	} `json:"error"`
}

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

func separateRequest(ctx context.Context, key string, contents string) (compileResponse, error) {
	slog.Debug("sending compile request")
	var c compileResponse
	timeout, cancel := context.WithTimeout(ctx, time.Minute*10)
	payload := map[string]any{
		"model": "z-ai/glm-5.3:free",
		"messages": []map[string]string{
			{"role": "system", "content": splitPrompt},
			{"role": "user", "content": contents},
		},
		"response_format": storySchema,
	}
	d, err := json.Marshal(payload)
	if err != nil {
		cancel()
		return c, err
	}
	req, err := http.NewRequestWithContext(timeout, "POST", "https://openrouter.ai/api/v1/chat/completions", bytes.NewReader(d))
	if err != nil {
		cancel()
		return c, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")

	res, err := http.DefaultClient.Do(req)
	slog.Debug("completed compile request")
	c.res = res
	c.err = err
	c.cancel = cancel
	return c, nil
}

type compileResponse struct {
	res    *http.Response
	err    error
	cancel context.CancelFunc
}

func readError(body io.ReadCloser) (modelErr, error) {
	var m modelErr
	if err := json.NewDecoder(body).Decode(&m); err != nil {
		return m, err
	}
	return m, nil
}

func (c compileResponse) parse(ctx context.Context) (storiesResponse, error) {
	defer c.cancel()
	var s storiesResponse
	if ctx.Err() != nil {
		return s, ctx.Err()
	}
	if c.err != nil {
		slog.Debug("failed to compile text", slog.Int("status-code", c.res.StatusCode))
		if c.res.Body != nil {
			c.res.Body.Close()
		}
		return s, c.err
	}
	defer c.res.Body.Close()

	if c.res.StatusCode != http.StatusOK {
		code := slog.Int("status-code", c.res.StatusCode)
		data, err := readError(c.res.Body)
		if err != nil {
			slog.Error("failed to parse res.body failure", code, slog.Any("err", err))
			return s, err
		}
		slog.Error("failed to parse res.body", code, slog.Any("err", data))
		if c.res.StatusCode == http.StatusTooManyRequests {
			return s, TOO_MANY_REQUESTS
		}

		return s, errors.New("failed to parse")
	}

	var response chatResponse
	if err := json.NewDecoder(c.res.Body).Decode(&response); err != nil {
		return s, err
	}
	var stories storiesResponse
	if response.Choices == nil {
		return s, errors.New("choices were empty")
	}
	if err := json.Unmarshal([]byte(response.Choices[0].Message.Content), &stories); err != nil {
		return s, err
	}
	return stories, nil

}

func sepStories(ctx context.Context, key string, txt string, retries int) (storiesResponse, error) {
	slog.Debug("compiling")
	var s storiesResponse

	lines := strings.Split(cleaner.Replace(txt), "\n")
	var b strings.Builder
	for index, line := range lines {
		fmt.Fprintf(&b, "%d: %s \n", index, line)
	}
	contents := b.String()
	timeout, cancel := context.WithTimeout(ctx, time.Minute*10)
	defer cancel()
	res, err := separateRequest(timeout, key, contents)
	if err != nil {
		slog.Error("failed to send compile request", slog.Any("err", err))
		return s, err
	}
	s, err = res.parse(ctx)
	if err != nil {
		slog.Error("failed to parse response", slog.Any("err", err))
		if errors.Is(err, TOO_MANY_REQUESTS) && retries+1 <= 3 {
			slog.Debug("too many requests waiting", slog.Int("retries-left", 3-retries))
			select {
			case <-time.After(time.Minute * 2):
				return sepStories(ctx, key, txt, retries+1)
			case <-ctx.Done():
				return s, err
			}
		}
		return s, err
	}
	all := s.Stories
	s.Stories = s.Stories[:0]
	for _, story := range all {
		if story.Start < 0 || story.End >= len(lines) || story.End < story.Start || story.Title == "" {
			continue
		}
		story.Id = uuid.NewString()
		story.Contents = strings.Join(lines[story.Start:story.End+1], " ")
		s.Stories = append(s.Stories, story)

	}
	slog.Debug("completed summary compilation")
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

type storiesResponse struct {
	Stories []story `json:"stories"`
}
