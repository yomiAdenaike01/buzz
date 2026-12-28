package aita

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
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

type Config struct {
	API_KEY  string
	BASE_DIR string
}

func Run(ctx context.Context, config Config) {
	start := time.Now()
	baseCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	logger := slog.Default().With(slog.Group("aita-pipeline"))
	toolLocations := installTools(baseCtx, logger)
	if toolLocations == nil {
		return
	}
	PIPELINE_ARTIFACTS_DIR := config.BASE_DIR + "/"
	dl := ytdlp.New().ExtractAudio().NoPlaylist().AudioFormat("mp3").Output(PIPELINE_ARTIFACTS_DIR + "%(id)s/" + "%(id)s.%(ext)s").PrintJSON()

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
		entryLogger := logger.With(slog.String("entry-id", entry.ID))
		dirPath := PIPELINE_ARTIFACTS_DIR + entry.ID
		out := filepath.Join(dirPath, "/", entry.ID+".txt")
		stat, err := os.Stat(out)
		if err != nil {
			logger.Error("failed to find or check file")
		}

		audioTracks, err := filepath.Glob(dirPath + "/" + entry.ID + "_chunk_*.mp3")
		if stat.Size() <= 0 {
			audioTracks, err = splitAudio(splitAudioInput{
				ctx:      groupctx,
				dir:      dirPath + "/",
				id:       entry.ID,
				toolPath: toolLocations[FFMPEG],
				logger:   entryLogger.With(slog.String("process", "split-audio")),
			})
		}

		if err != nil {
			logger.Error("failed to split audio", slog.String("entry-id", entry.ID), slog.String("dir", dirPath))
			continue
		}
		if len(audioTracks) == 0 {
			logger.Error("No audio tracks found", slog.String("entry-id", entry.ID), slog.String("dir", dirPath))
			continue
		}
		group.Go(func() error {
			processStart := time.Now()
			stories, err := tracksToStories(groupctx, entry.ID, dirPath, audioTracks, config.API_KEY)
			if err != nil {
				return err
			}
			storieslist, err := saveStories(entry.ID, PIPELINE_ARTIFACTS_DIR, stories.Stories)
			if err != nil {
				logger.Error("failed to save stories", slog.String("entry-id", entry.ID))
			}

			if err := enhanceStoriesSpeech(groupctx, entry.ID, config.API_KEY, storieslist); err != nil {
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

func saveStories(id string, dirPath string, stories []story) ([]story, error) {
	ref := stories
	storiesWithPaths := stories[:0]
	for index, story := range ref {
		data, err := json.Marshal(story)
		if err != nil {
			return nil, err
		}
		dir := filepath.Join(dirPath, "/", story.Id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		storypath := fmt.Sprintf("%s/%s-story-%d.json", dir, id, index)
		if err := os.WriteFile(storypath, data, 0o644); err != nil {
			return nil, err
		}
		story.path = storypath
		storiesWithPaths = append(storiesWithPaths, story)
	}

	return storiesWithPaths, nil
}
