package aita

import (
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"os"
	"path/filepath"
)

func cached(dir string, request []byte, call func() ([]byte, error)) ([]byte, error) {
	sum := sha256.Sum256(request)
	path := filepath.Join(dir, hex.EncodeToString(sum[:]))

	if data, err := os.ReadFile(path); err == nil {
		slog.Debug("using cached response", slog.String("path", path))
		return data, nil
	}
	data, err := call()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return nil, err
	}
	return data, nil
}
