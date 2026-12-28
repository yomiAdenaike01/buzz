package config

import (
	"log/slog"
	"os"
	"path/filepath"
)

type loglevel string

const (
	DEBUG loglevel = "DEBUG"
	ERROR loglevel = "ERROR"
	INFO  loglevel = "INFO"
)

func (a AppConfig) Sloglevel() slog.Level {
	sloglvl, ok := map[loglevel]slog.Level{
		DEBUG: slog.LevelDebug,
		ERROR: slog.LevelError,
		INFO:  slog.LevelInfo,
	}[a.logLevel]
	if !ok {
		return slog.LevelDebug
	}
	return sloglvl
}

func (a AppConfig) Loglevel() loglevel {
	return a.logLevel
}

type AppConfig struct {
	logLevel               loglevel
	CLOUD_FLARE_ACCOUNT_ID string
	CLOUD_FLARE_AI_MODEL   string
	CLOUD_FLARE_API_TOKEN  string
	CONFIG_DIR             string
	DATABASE_URL           string
	OLLAMA_URL             string
	EMBED_MODEL            string
	OPENROUTER_APIKEY      string
	PORT                   string
}

func (a AppConfig) GetConfigFilePath(filename string) string {
	configDir := a.GetConfigDir()
	if configDir == nil {
		return ""
	}
	return filepath.Clean(filepath.Join(*configDir, filename))
}

func (a AppConfig) GetConfigDir() *string {
	cwd, err := os.Getwd()
	if err != nil {
		return nil
	}
	path := filepath.Clean(filepath.Join(cwd, "../", a.CONFIG_DIR))
	return &path

}
func New() AppConfig {
	return AppConfig{
		logLevel:               loglevel(envOr("LOG_LEVEL", "DEBUG")),
		CLOUD_FLARE_ACCOUNT_ID: os.Getenv("CT_ACCOUNT_ID"),
		CLOUD_FLARE_AI_MODEL:   os.Getenv("CT_AI_MODEL"),
		CLOUD_FLARE_API_TOKEN:  os.Getenv("CT_API_TOKEN"),
		CONFIG_DIR:             os.Getenv("CONFIG_DIR"),
		DATABASE_URL:           os.Getenv("DATABASE_URL"),
		OLLAMA_URL:             envOr("OLLAMA_URL", "http://localhost:55000"),
		EMBED_MODEL:            envOr("EMBED_MODEL", "nomic-embed-text"),
		PORT:                   envOr("PORT", "9080"),
		OPENROUTER_APIKEY:      envOr("OPENROUTER_API_KEY", "NOT_FOUND"),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
