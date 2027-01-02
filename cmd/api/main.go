package main

import (
	"context"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"time"

	"github.com/yomiAdenaike01/buzz-core/internals/config"
	"github.com/yomiAdenaike01/buzz-core/internals/handlers"
	"github.com/yomiAdenaike01/buzz-core/internals/r2"
	"github.com/yomiAdenaike01/buzz-core/internals/services"
	"github.com/yomiAdenaike01/buzz-core/internals/store"
	"github.com/yomiAdenaike01/buzz-core/internals/web"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	_, appConfig := config.New()
	slog.Default().Debug("set log level", slog.String("level", string(appConfig.Loglevel())))

	m := http.NewServeMux()
	port := fmt.Sprintf(":%s", appConfig.PORT)

	questions, err := store.NewQuestions(ctx, appConfig)
	games := store.NewGames()
	decks := store.NewDecks(nil)
	if err != nil {
		log.Fatalf("Failed to set up store err=%v", err)
	}
	lobby := services.NewLobby(ctx, services.NewLobbyInput{
		Questions: questions,
		Games:     games,
		Decks:     decks,
	})

	client := r2.New("processed-stories", r2.Config{
		Bearer:    appConfig.CLOUDFLARE_BEARER_TOKEN,
		PublicUrl: appConfig.CLOUDFLARE_R2_URL,
		AccountId: appConfig.CLOUDFLARE_ACCOUNT_ID,
	})

	h := handlers.New(lobby)
	m.HandleFunc("GET /stories", func(w http.ResponseWriter, r *http.Request) {
		if err != nil {
			web.Err(w, http.StatusNotFound, "")
			return
		}
		url := client.Url("stories/index.json")
		req, err := http.NewRequestWithContext(r.Context(), "GET", url, nil)
		if err != nil {
			web.Err(w, http.StatusInternalServerError, err.Error())
			return
		}
		http.Redirect(w, req, url, http.StatusPermanentRedirect)
	})
	m.HandleFunc("POST /create-game", h.NewGame)
	m.HandleFunc("GET /connect", h.Join)
	m.HandleFunc("GET /reconnect", h.Reconnect)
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
