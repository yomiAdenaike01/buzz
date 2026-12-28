package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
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

func loadEnvOrThrow() {
	_, b, _, _ := runtime.Caller(0)
	wd, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	log.Println("wd->", wd, "b->", b)
	basePath := filepath.Join(filepath.Dir(b), "..", "..")
	envPath := filepath.Join(basePath, ".env.local")
	if err := godotenv.Load(envPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			slog.Info("no .env file found, using environment variables", slog.String("path", envPath))
			return
		}
	}
}

func loadLogger() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	})))

}
func main() {
	loadLogger()
	loadEnvOrThrow()
	appConfig := config.NewConfig()

	ctx, cancel := context.WithCancel(context.Background())
	go aita.Run(ctx, appConfig.OPENROUTER_APIKEY)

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
