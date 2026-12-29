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
	"time"
)

const (
	OPENROUTER_URL = "https://openrouter.ai/api/v1"
	MAX_RETRIES    = 3
	RETRY_DELAY    = time.Minute * 2
)

type openrouter struct {
	url        string
	key        string
	retryDelay time.Duration
}

type openrouterRequest struct {
	path        string
	contentType string
	body        []byte
	timeout     time.Duration
}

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

func newOpenrouter(key string) *openrouter {
	return &openrouter{
		url:        OPENROUTER_URL,
		key:        key,
		retryDelay: RETRY_DELAY,
	}
}

func (o *openrouter) send(ctx context.Context, request openrouterRequest) ([]byte, error) {
	for attempt := 1; ; attempt++ {
		data, retryAfter, err := o.sendOnce(ctx, request)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, TOO_MANY_REQUESTS) || attempt > MAX_RETRIES {
			return nil, err
		}
		wait := max(retryAfter, o.retryDelay*time.Duration(attempt))
		slog.Debug("too many requests waiting", slog.String("path", request.path), slog.Int("attempt", attempt), slog.Duration("wait", time.Duration(wait.Seconds())))
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (o *openrouter) sendOnce(ctx context.Context, request openrouterRequest) ([]byte, time.Duration, error) {
	timeout, cancel := context.WithTimeout(ctx, request.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(timeout, http.MethodPost, o.url+request.path, bytes.NewReader(request.body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+o.key)
	req.Header.Set("Content-Type", request.contentType)

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, 0, err
	}
	if res.StatusCode == http.StatusOK {
		return data, 0, nil
	}

	var m modelErr
	if err := json.Unmarshal(data, &m); err != nil {
		slog.Debug("error response was not json", slog.Any("err", err))
	}
	if res.StatusCode == http.StatusTooManyRequests {
		retryAfter := time.Duration(m.Error.Metadata.RetryInSeconds) * time.Second
		return nil, retryAfter, fmt.Errorf("openrouter %s: %w: %s", request.path, TOO_MANY_REQUESTS, data)
	}
	return nil, 0, fmt.Errorf("openrouter %s %d: %s", request.path, res.StatusCode, data)
}
