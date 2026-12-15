package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"time"

	"github.com/joho/godotenv"
	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/handlers"
	serviceClients "github.com/yomiAdenaike01/buzz-core/internals/service-clients"
	"github.com/yomiAdenaike01/buzz-core/internals/services"
	"github.com/yomiAdenaike01/buzz-core/internals/store"
)

func main() {
	_, b, _, _ := runtime.Caller(0)
	basePath := filepath.Join(filepath.Dir(b), "..", "..") // adjust if this file is deep in /internals
	envPath := filepath.Join(basePath, ".env")
	err := godotenv.Load(envPath)
	if err != nil {
		log.Println("No .env file found, falling back to OS env vars")
		return
	}
	appConfig := config.NewConfig()
	m := http.NewServeMux()
	port := ":9080"

	appStore, err := store.NewStore(context.Background(), appConfig)
	if err != nil {
		log.Fatalf("Failed to set up store err=%v", err)
	}
	clients := serviceClients.New(appConfig, appStore)
	gameService := services.NewGameService(appStore, clients)
	deckService := services.NewDeckService(appStore.DeckStore, clients.Embed)
	go clients.BuildChallenges(appStore)
	h := handlers.NewHandlers(gameService, deckService)

	m.HandleFunc("POST /create-game", h.HandleCreateGame)
	m.HandleFunc("GET /connect", h.HandleConnectToGame)
	m.HandleFunc("POST /deck", h.HandleCreateDeck)
	m.HandleFunc("GET /prompts", h.HandleGetPrompts)
	m.HandleFunc("GET /healthz", h.HandleHealtchCheck)

	s := &http.Server{
		Handler: m,
		Addr:    port,
	}
	ctx, cancel := signal.NotifyContext(context.TODO(), os.Interrupt)

	defer cancel()
	go func() {
		log.Printf("Starting server on port=%s", port)
		if err := s.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("Failed to start server at port %s err=%s", port, err.Error())
		}
	}()
	<-ctx.Done()
	log.Println("Server shutting down")
	c, cancel := context.WithTimeout(ctx, time.Second*10)
	defer cancel()
	appStore.Shutdown(c)

	if err := s.Shutdown(c); err != nil {
		panic(err)
	}
}
