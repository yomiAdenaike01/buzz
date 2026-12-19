package store

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/jmoiron/sqlx"
	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/question"
)

type Questions struct {
	// mu guards ongoingGames: HTTP handlers and Game.Stop (via RemoveGame) touch it concurrently
	mu           sync.RWMutex
	logger       *slog.Logger
	questionsSet []question.Question
	config       config.AppConfig
	db           *sqlx.DB
}

func (s *Questions) FindAll() []question.Question {
	return s.questionsSet
}

func (s *Questions) LoadRemoteChallengesFromFile() bool {
	logger := slog.Default().With(slog.Group("load-remote-challenges"))

	configFilePath := s.config.GetConfigFilePath("posts.json")
	logger.Info("Loading content", slog.String("file-path", configFilePath))

	_, err := os.Stat(configFilePath)
	if err != nil && errors.Is(err, os.ErrExist) {
		logger.Warn("File doesn't exist", slog.String("path", configFilePath))
		return false
	}
	f, err := os.ReadFile(configFilePath)
	if err != nil {
		return false
	}
	configQuestions, err := question.ParseList(f)
	if err != nil {
		return false
	}
	s.append(configQuestions)
	return true
}

func (s *Questions) SaveFetchedChallenges(questions []question.Question) error {
	configDir := s.config.GetConfigDir()
	savePath := filepath.Clean(filepath.Join(*configDir, "posts.json"))
	saveData, err := json.Marshal(questions)
	if err != nil {
		s.logger.Error("failed to save data, err", slog.Any("err", err))
	}
	err = os.WriteFile(savePath, saveData, 0o600)
	if err != nil {
		s.logger.Error("failed to save file err", slog.Any("err", err))
		return err
	}
	return err
}

func (s *Questions) append(newQuestions []question.Question) {
	s.questionsSet = append(s.questionsSet, newQuestions...)
}

func NewQuestions(ctx context.Context, cfg config.AppConfig) (*Questions, error) {
	logger := slog.Default().With(slog.Group("questions-store"))
	questionsByCat, err := LoadDeck()
	if err != nil {
		logger.Error("failed to load questions", slog.Any("error", err))
		return nil, err
	}
	questions, err := sampleQuestions(questionsByCat)
	if err != nil {
		return nil, err
	}
	db, err := NewDb(ctx, cfg.DATABASE_URL)
	if err != nil {
		logger.Error("failed to load db", slog.Any("err", err))
		return nil, nil
	}
	return &Questions{
		config:       cfg,
		logger:       logger,
		questionsSet: questions,
		db:           db,
	}, nil
}
