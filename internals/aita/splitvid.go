package aita

import (
	"context"
	"log/slog"
	"os/exec"
	"path/filepath"
)

type splitAudioInput struct {
	ctx      context.Context
	dir      string
	id       string
	toolPath string
	logger   *slog.Logger
}

func splitAudio(input splitAudioInput) ([]string, error) {
	l := input.logger
	playPath := input.dir + input.id + ".mp3"
	chunkPathPrfx := input.id + "_" + "chunk_"
	dest := filepath.Join(input.dir, chunkPathPrfx+"%03d.mp3")
	l.Debug("splitting ffmpeg audio into chunks", slog.String("dest", dest), slog.String("audio-path", playPath))
	cmd := exec.CommandContext(input.ctx, input.toolPath, "-loglevel", "error",
		"-i", playPath,
		"-vn", "-ac", "1", "-ar", "16000", "-b:a", "48k",
		"-f", "segment",
		"-segment_time", "600",
		"-reset_timestamps", "1",
		dest,
	)
	_, err := cmd.CombinedOutput()
	if err != nil {
		return nil, err
	}
	matches, err := filepath.Glob(input.dir + chunkPathPrfx + "*.mp3")
	if err != nil {
		return nil, err
	}
	return matches, nil
}
