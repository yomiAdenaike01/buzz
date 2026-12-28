package aita

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/lrstanley/go-ytdlp"
)

type tools string

const (
	FFMPEG tools = "ffmpeg"
)

func installTools(ctx context.Context, logger *slog.Logger) map[tools]string {
	installTimeout, cancel := context.WithTimeout(ctx, time.Minute*3)
	defer cancel()
	logger.Info("installing tools")
	result, err := ytdlp.InstallAll(installTimeout)
	if err != nil {
		logger.Error("failed to install tools", slog.Any("err", err))
		return nil
	}
	toolLocations := make(map[tools]string, len(result))
	for _, res := range result {
		logger.Info("installer-result", slog.String("exec-path", res.Executable), slog.String("version", res.Version), slog.Bool("downloaded", res.Downloaded), slog.Bool("from-cache", res.FromCache))
		slashes := strings.Split(res.Executable, "/")
		toolName := slashes[len(slashes)-1]
		if toolName == "" {
			continue
		}
		tool := tools(toolName)
		if tool != "" {
			toolLocations[tool] = res.Executable
		}

	}
	logger.Info("starting pipeline")
	return toolLocations
}
