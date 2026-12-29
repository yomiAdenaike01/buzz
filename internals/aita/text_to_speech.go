package aita

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sync/errgroup"
)

func (p *pipeline) enhanceStoriesSpeech(id string, stories []story) error {
	g, gctx := errgroup.WithContext(p.ctx)
	g.SetLimit(3)
	for index, story := range stories {
		g.Go(func() error {
			l := slog.With(slog.String("id", id), slog.String("title", story.Title))
			dir := filepath.Dir(story.path)
			filename := filepath.Join(dir, fmt.Sprintf("transcribed-story-%s-%d.mp3", id, index))
			if stat, err := os.Stat(filename); err == nil && stat.Size() > 0 {
				l.Debug("file already exists", slog.String("filename", filename))
				return nil
			}
			l.Debug("requesting enhanced speech")
			audio, err := p.openrouter.requestEnhancedSpeech(gctx, p.cacheDir(id), story.Contents)
			if err != nil {
				return fmt.Errorf("enhance speech %q: %w", story.Title, err)
			}
			if err := os.WriteFile(filename, audio, 0o644); err != nil {
				return err
			}
			l.Debug("created file", slog.String("filename", filename))
			return nil

		})
	}
	return g.Wait()
}

func (o *openrouter) requestEnhancedSpeech(ctx context.Context, cacheDir string, contents string) ([]byte, error) {
	body, err := json.Marshal(map[string]any{
		"model":           "fish-audio/s3-pro:free",
		"input":           contents,
		"response_format": "mp3",
		"provider":        map[string]any{"only": []string{"fish-audio"}},
	})
	if err != nil {
		return nil, err
	}
	return cached(cacheDir, body, func() ([]byte, error) {
		audio, err := o.send(ctx, openrouterRequest{
			path:        "/audio/speech",
			contentType: "application/json",
			body:        body,
			timeout:     time.Minute * 20,
		})
		if err != nil {
			return nil, err
		}
		if len(audio) == 0 {
			return nil, errors.New("speech response was empty")
		}
		return audio, nil
	})
}
