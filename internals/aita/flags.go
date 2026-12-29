package aita

import (
	"log/slog"
	"os"
	"path/filepath"
)

const (
	DOWNLOAD_DONE = "download-done"
	CHUNKS_DONE   = "chunk-done"
	UPLOAD_DONE   = "upload-done"
)

func writeDoneFile(dir string, donefilename string) error {
	err := os.WriteFile(filepath.Join(dir, donefilename), []byte{}, 0o644)
	if err != nil {
		slog.Error("failed to check done path", slog.Any("err", err))
		return err
	}
	return nil
}

func doneFileExists(dir string, donefilename string) bool {
	f, err := os.Stat(filepath.Join(dir, donefilename))
	if err != nil {
		slog.Error("failed to check done path", slog.Any("err", err))
		return false
	}
	return f != nil
}
