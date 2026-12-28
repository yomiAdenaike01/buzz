package aita

import (
	"context"
	"os/exec"
	"path/filepath"
)

func splitAudio(ctx context.Context, id string, ffmpegPath string) ([]string, error) {
	playPath := id + ".mp3"
	chunkPathPrfx := id + "_" + "chunk_"
	cmd := exec.CommandContext(ctx, ffmpegPath, "-loglevel", "error",
		"-i", playPath,
		"-vn", "-ac", "1", "-ar", "16000", "-b:a", "48k",
		"-f", "segment",
		"-segment_time", "600",
		"-reset_timestamps", "1",
		filepath.Join(filepath.Dir(playPath), chunkPathPrfx+"%03d.mp3"))
	_, err := cmd.CombinedOutput()
	if err != nil {
		return nil, err
	}
	matches, err := filepath.Glob(chunkPathPrfx + "*.mp3")
	if err != nil {
		return nil, err
	}
	return matches, nil
}
