package config

import (
	"embed"
	"encoding/json"
	"os"
	"path/filepath"
)

//go:embed questions_by_category.json
var files embed.FS

type AppConfig struct {
	CLOUD_FLARE_ACCOUNT_ID string
	CLOUD_FLARE_AI_MODEL   string
	CLOUD_FLARE_API_TOKEN  string
	CONFIG_DIR             string
	DATABASE_URL           string
	OLLAMA_URL             string
	EMBED_MODEL            string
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
func NewConfig() AppConfig {
	return AppConfig{
		CLOUD_FLARE_ACCOUNT_ID: os.Getenv("CT_ACCOUNT_ID"),
		CLOUD_FLARE_AI_MODEL:   os.Getenv("CT_AI_MODEL"),
		CLOUD_FLARE_API_TOKEN:  os.Getenv("CT_API_TOKEN"),
		CONFIG_DIR:             os.Getenv("CONFIG_DIR"),
		DATABASE_URL:           os.Getenv("DATABASE_URL"),
		OLLAMA_URL:             envOr("OLLAMA_URL", "http://localhost:55000"),
		EMBED_MODEL:            envOr("EMBED_MODEL", "nomic-embed-text"),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func LoadDeck() (*map[string][]Question, error) {
	data, err := files.ReadFile("questions_by_category.json")
	if err != nil {
		return nil, err
	}
	var inputsByCat map[string][]QuestionInput
	if err := json.Unmarshal(data, &inputsByCat); err != nil {
		return nil, err
	}
	questionsByCat := make(map[string][]Question, len(inputsByCat))
	for category, inputs := range inputsByCat {
		for i := range inputs {
			inputs[i].Category = category
		}
		questionsByCat[category] = newQuestions(inputs)
	}
	return &questionsByCat, nil
}
