package aita

import (
	"context"
	"log/slog"
	"time"

	"github.com/lrstanley/go-ytdlp"
	"golang.org/x/sync/errgroup"
)

type job struct {
	index int
	path  string
	id    string
}
type result struct {
	script string
	job
}

const BATCH_SIZE = 1

func Run(ctx context.Context, openRouterKey string) {
	start := time.Now()
	baseCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	logger := slog.Default().With(slog.Group("aita-pipeline"))
	toolLocations := installTools(baseCtx, logger)
	if toolLocations == nil {
		return
	}

	dl := ytdlp.New().ExtractAudio().NoPlaylist().AudioFormat("mp3").Output("%(id)s.%(ext)s").PrintJSON()

	pendingVideos := []string{
		"https://www.youtube.com/watch?v=gKJ6odJyXC8&t=1s&pp=ygULYWl0YSByZWRkaXQ%3D",
	}
	group, groupctx := errgroup.WithContext(baseCtx)
	group.SetLimit(BATCH_SIZE)
	timeout, cancel := context.WithTimeout(groupctx, time.Hour*time.Duration(len(pendingVideos)))
	defer cancel()

	lastIndex := 0
	nextStart := max(0, lastIndex) * BATCH_SIZE
	nextEnd := min(len(pendingVideos), nextStart+BATCH_SIZE)
	batch := pendingVideos[nextStart:nextEnd]
	logger.Info("download batch", slog.Any("batch", batch))
	results, err := dl.Run(timeout, batch...)
	if err != nil {
		logger.Error("failed to run downloader", slog.Any("err", err))
		return
	}
	entries, err := results.GetExtractedInfo()
	if err != nil {
		return
	}
	for _, entry := range entries {
		audioTracks, err := splitAudio(groupctx, entry.ID, toolLocations[FFMPEG])
		if err != nil {
			continue
		}
		if len(audioTracks) == 0 {
			continue
		}
		group.Go(func() error {
			processStart := time.Now()
			stories, err := tracksToStories(groupctx, entry.ID, audioTracks, openRouterKey)
			if err != nil {
				return err
			}
			if err := enhanceStoriesSpeech(groupctx, entry.ID, openRouterKey, stories.Stories); err != nil {
				return err
			}
			logger.Info("completed pipeline for entry", slog.String("entry-id", entry.ID), slog.Float64("duration(s)", time.Since(processStart).Seconds()))

			return nil
		})
	}
	if err = group.Wait(); err != nil {
		logger.Error("failure in pipeline", slog.Any("err", err))
	}
	cancel()
	logger.Info("run complete", slog.Float64("duration(s)", time.Since(start).Seconds()))

}
