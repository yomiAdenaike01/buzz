package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/jmoiron/sqlx"
	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/question"
)

type Questions struct {
	// mu guards ongoingGames: HTTP handlers and Game.Stop (via RemoveGame) touch it concurrently
	mu sync.RWMutex

	questionsSet []question.Question
	config       config.AppConfig
	db           *sqlx.DB
}

func (s *Questions) FindAll() []question.Question {
	return s.questionsSet
}

func (s *Questions) LoadRemoteChallengesFromFile() bool {
	configFilePath := s.config.GetConfigFilePath("posts.json")
	log.Printf("[LoadRemoteChallengesFromFile] Loading content from %s", configFilePath)
	_, err := os.Stat(configFilePath)
	if err != nil && errors.Is(err, os.ErrExist) {
		log.Println("[LoadRemoteChallengesFromFile]: File doesn't exist")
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
	s.AppendQuestions(configQuestions)
	return true
}

func (s *Questions) SaveFetchedChallenges(questions []question.Question) error {
	configDir := s.config.GetConfigDir()
	savePath := filepath.Clean(filepath.Join(*configDir, "posts.json"))
	saveData, err := json.Marshal(questions)
	if err != nil {
		log.Printf("Failed to save data, err=%s", err.Error())
	}
	err = os.WriteFile(savePath, saveData, 0o600)
	if err != nil {
		log.Printf("Failed to save file err=%s", err.Error())
		return err
	}
	return err
}

func (s *Questions) AppendQuestions(newQuestions []question.Question) {
	s.questionsSet = append(s.questionsSet, newQuestions...)
}

func NewQuestions(ctx context.Context, cfg config.AppConfig) (*Questions, error) {
	questionsByCat, err := LoadDeck()
	if err != nil {
		return nil, fmt.Errorf("load questions: %w", err)
	}
	questions, err := sampleQuestions(questionsByCat)
	if err != nil {
		return nil, err
	}
	db, err := NewDb(ctx, cfg.DATABASE_URL)
	if err != nil {
		return nil, err
	}
	return &Questions{
		config:       cfg,
		questionsSet: questions,
		db:           db,
	}, nil
}
