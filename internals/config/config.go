package config

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/joho/godotenv"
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
	ENV                      string
	logLevel                 loglevel
	CLOUDFLARE_ACCOUNT_ID    string
	CLOUDFLARE_BEARER_TOKEN  string
	CONFIG_DIR               string
	DATABASE_URL             string
	OLLAMA_URL               string
	EMBED_MODEL              string
	OPENROUTER_APIKEY        string
	CLOUDFLARE_R2_URL        string
	PORT                     string
	CLOUDFLARE_R2_BUCKETNAME string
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

func loadEnvOrThrow() string {
	wd, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	envPath := filepath.Join(wd, ".env.local")
	if err := godotenv.Load(envPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			slog.Info("no .env file found, using environment variables", slog.String("path", envPath))
			return wd
		}
	}
	return wd
}

func loadLogger(lvl slog.Level) {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: lvl,
	})))

}
func New() (string, AppConfig) {
	wd := loadEnvOrThrow()
	cfg := AppConfig{
		ENV:                      envOr("ENV", "local"),
		logLevel:                 loglevel(envOr("LOG_LEVEL", "DEBUG")),
		CONFIG_DIR:               os.Getenv("CONFIG_DIR"),
		DATABASE_URL:             os.Getenv("DATABASE_URL"),
		OLLAMA_URL:               envOr("OLLAMA_URL", "http://localhost:55000"),
		EMBED_MODEL:              envOr("EMBED_MODEL", "nomic-embed-text"),
		PORT:                     envOr("PORT", "9080"),
		CLOUDFLARE_ACCOUNT_ID:    envOr("CLOUDFLARE_ACCOUNT_ID", "NOT_FOUND"),
		CLOUDFLARE_BEARER_TOKEN:  envOr("CLOUDFLARE_BEARER_TOKEN", "NOT_FOUND"),
		OPENROUTER_APIKEY:        envOr("OPENROUTER_API_KEY", "NOT_FOUND"),
		CLOUDFLARE_R2_URL:        envOr("CLOUDFLARE_R2_URL", "NOT_FOUND"),
		CLOUDFLARE_R2_BUCKETNAME: envOr("CLOUDFLARE_R2_BUCKETNAME", "NOT_FOUND"),
	}
	loadLogger(cfg.Sloglevel())
	return wd, cfg
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
