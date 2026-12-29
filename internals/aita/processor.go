package aita

import (
	"errors"
	"log/slog"
	"path/filepath"
)

func (p *pipeline) splitChunks(id string) ([]string, error) {
	entryLogger := slog.Default().With(slog.String("entry-id", id))

	dirPath := filepath.Join(p.baseDir, id)

	var audioTracks []string
	var err error

	if doneFileExists(dirPath, CHUNKS_DONE) {
		audioTracks, err = filepath.Glob(filepath.Join(dirPath, id+"_chunk_*.mp3"))
	} else {
		audioTracks, err = splitAudio(splitAudioInput{
			ctx:      p.ctx,
			dir:      dirPath + "/",
			id:       id,
			toolPath: p.ffmpegPath,
			logger:   entryLogger.With(slog.String("process", "split-audio")),
		})
	}

	if err != nil {
		entryLogger.Error("failed to split audio", slog.String("dir", dirPath), slog.Any("err", err))
		return nil, err
	}
	if len(audioTracks) == 0 {
		entryLogger.Error("No audio tracks found", slog.String("dir", dirPath))
		return nil, errors.New("no audio tracks found")
	}
	return audioTracks, nil
}
