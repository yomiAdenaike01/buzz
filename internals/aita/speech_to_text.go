package aita

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

// get all file paths, transcribe each and merge into stories
func tracksToStories(ctx context.Context, id string, filePaths []string, key string) (storiesResponse, error) {
	var s storiesResponse
	slog.Debug("starting transcription", slog.Any("paths", filePaths))
	results := make([]result, len(filePaths))
	timeout, cancel := context.WithTimeout(ctx, time.Duration(time.Minute*time.Duration(10*len(filePaths))))
	defer cancel()
	g, gctx := errgroup.WithContext(timeout)
	g.SetLimit(3)
	for index, file := range filePaths {
		g.Go(func() error {
			result, err := speechToText(gctx, job{
				path:  file,
				index: index,
				id:    uuid.NewString(),
			}, key)
			if err != nil {
				return err
			}
			results[index] = result
			return nil
		})
	}
	if err := g.Wait(); err != nil {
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
	err := os.WriteFile(id+".txt", builder.Bytes(), 0o644)
	if err != nil {
		return s, err
	}
	stories, err := sepStories(timeout, key, builder.String(), 1)
	if err != nil {
		return s, err
	}
	builder.Reset()
	return stories, nil
}
