package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/joho/godotenv"
	"github.com/yomiAdenaike01/buzz-core/internals/aita"
	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/handlers"
	serviceClients "github.com/yomiAdenaike01/buzz-core/internals/service-clients"
	"github.com/yomiAdenaike01/buzz-core/internals/services"
	"github.com/yomiAdenaike01/buzz-core/internals/store"
	"github.com/yomiAdenaike01/buzz-core/internals/web"
)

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
func main() {
	wd := loadEnvOrThrow()
	appConfig := config.New()
	loadLogger(appConfig.Sloglevel())
	slog.Default().Debug("set log level", slog.String("level", string(appConfig.Loglevel())))

	ctx, cancel := context.WithCancel(context.Background())
	pipelineartifacts := filepath.Join(wd, "pipeline-artifacts")
	// go aita.Run(ctx, aita.Config{
	// 	API_KEY:  appConfig.OPENROUTER_APIKEY,
	// 	BASE_DIR: pipelineartifacts,
	// })
	artifacts, err := aita.Load(ctx, pipelineartifacts)
	if err != nil {
		slog.Error("failed to load aita artifiacts")
	}

	m := http.NewServeMux()
	port := fmt.Sprintf(":%s", appConfig.PORT)

	questions, err := store.NewQuestions(ctx, appConfig)
	games := store.NewGames()
	decks := store.NewDecks(nil)
	if err != nil {
		log.Fatalf("Failed to set up store err=%v", err)
	}
	clients := serviceClients.New(appConfig, questions)
	lobby := services.NewLobby(ctx, services.NewLobbyInput{
		Questions: questions,
		Games:     games,
		Decks:     decks,
	})

	h := handlers.New(lobby, services.NewDecks(decks, clients.Embed))

	m.HandleFunc("GET /stories/audio/{id}", func(w http.ResponseWriter, r *http.Request) {
		audioId := r.PathValue("id")
		if audioId == "" {
			web.Err(w, http.StatusNotFound, "")
			return
		}
		for _, a := range artifacts {
			if a.Id != audioId || a.Mediapath == nil {
				continue
			}
			http.ServeFile(w, r, *a.Mediapath)
			return
		}
	})
	m.HandleFunc("GET /stories", func(w http.ResponseWriter, r *http.Request) {
		if err != nil {
			web.Err(w, http.StatusNotFound, "")
			return
		}
		data, err := json.Marshal(artifacts)
		if err != nil {
			web.Err(w, http.StatusInternalServerError, "")
			return
		}
		w.Header().Add("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(data)
	})
	m.HandleFunc("POST /create-game", h.NewGame)
	m.HandleFunc("GET /connect", h.Join)
	m.HandleFunc("GET /reconnect", h.Reconnect)
	m.HandleFunc("POST /deck", h.NewDeck)
	m.HandleFunc("GET /prompts", h.HandleGetPrompts)
	m.HandleFunc("GET /healthz", h.IsHealthy)

	srv := web.New(ctx, m, port)
	<-srv.Serve(ctx)
	cancel()

	timeout, cancel := context.WithTimeout(ctx, time.Second*10)

	defer cancel()
	games.EndAll(timeout)
	srv.Stop(timeout)

}
