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
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sync/errgroup"
)

func enhanceStoriesSpeech(ctx context.Context, id string, key string, stories []story) error {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(3)
	for index, story := range stories {
		g.Go(func() error {
			l := slog.With(slog.String("id", id), slog.String("title", story.Title))
			l.Debug("requesting enhanced speech")
			dir := filepath.Dir(story.path)
			filename := fmt.Sprintf("%s/transcribed-story-%s-%d.mp3", dir, id, index)
			if stat, err := os.Stat(filename); err == nil && stat != nil && stat.Size() > 0 {
				l.Debug("file already exists", slog.String("filename", filename))
				return nil
			}
			retries := 4
			response, err := requestEnhancedSpeech(gctx, story.Contents, key, retries)
			if response == nil || err != nil {
				return err
			}
			l.Debug("completed transcription")

			f, err := os.Create(filename)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, bytes.NewReader(response)); err != nil {
				return err
			}
			l.Debug("created file", slog.String("filename", filename))
			return nil

		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	return nil

}

func requestEnhancedSpeech(ctx context.Context, contents string, key string, retriesLeft int) ([]byte, error) {
	input, err := json.Marshal(map[string]any{
		"model":           "fish-audio/s3-pro:free",
		"input":           contents,
		"response_format": "mp3",
		"provider":        map[string]any{"only": []string{"fish-audio"}},
	})
	if err != nil {
		return nil, err
	}
	timeout, cancel := context.WithTimeout(ctx, time.Minute*20)
	defer cancel()
	req, err := http.NewRequestWithContext(timeout, "POST", "https://openrouter.ai/api/v1/audio/speech", bytes.NewReader(input))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if res == nil {
		return nil, errors.New("request empty")
	}
	if err != nil {
		return nil, err
	}
	if res.Body == nil {
		return nil, errors.New("request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		if res.StatusCode == http.StatusTooManyRequests {
			if retriesLeft-1 >= 0 {
				select {
				case <-time.After((time.Minute * 2) * time.Duration(max(4-retriesLeft, 1))):
					return requestEnhancedSpeech(ctx, contents, key, retriesLeft-1)
				case <-ctx.Done():
					return nil, nil
				}

			}
		}
	}
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	return data, nil
}
