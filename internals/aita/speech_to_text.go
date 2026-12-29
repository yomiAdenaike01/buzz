package aita

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

// get all file paths, transcribe each and merge into stories
func (p *pipeline) tracksToStories(id string, filePaths []string) (storiesResponse, error) {
	var s storiesResponse
	transcriptionTxt := filepath.Join(p.baseDir, id, id+".txt")

	existing, err := os.ReadFile(transcriptionTxt)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return s, err
	}
	if len(existing) > 0 {
		slog.Debug("stories already saved as txt, separating")
		return p.openrouter.splitIntoStories(p.ctx, p.cacheDir(id), string(existing))
	}
	if len(filePaths) == 0 {
		return s, errors.New("no files found")
	}
	slog.Debug("starting transcription", slog.Any("paths", filePaths))
	timeout, cancel := context.WithTimeout(p.ctx, time.Duration(time.Minute*time.Duration(10*len(filePaths))))
	defer cancel()
	results := make([]result, len(filePaths))

	g, gctx := errgroup.WithContext(timeout)
	g.SetLimit(3)
	for index, file := range filePaths {
		g.Go(func() error {
			result, err := p.openrouter.speechToText(gctx, job{
				path:  file,
				index: index,
				id:    uuid.NewString(),
			})
			if err != nil {
				return err
			}
			results[index] = result
			return nil
		})
	}
	if err = g.Wait(); err != nil {
		return s, err
	}
	// with all the text send to llm to piece together
	builder := new(bytes.Buffer)
	for idx, r := range results {
		if builder.Len() != 0 && idx != 0 {
			fmt.Fprintf(builder, " ")
		}
		if _, err := builder.WriteString(r.script); err != nil {
			return s, err
		}
	}
	err = os.WriteFile(transcriptionTxt, builder.Bytes(), 0o644)
	if err != nil {
		return s, err
	}

	return p.openrouter.splitIntoStories(p.ctx, p.cacheDir(id), builder.String())
}
