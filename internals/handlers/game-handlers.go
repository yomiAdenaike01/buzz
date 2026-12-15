package handlers

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/yomiAdenaike01/buzz-core/internals/game"
	"github.com/yomiAdenaike01/buzz-core/internals/responses"
	serviceClients "github.com/yomiAdenaike01/buzz-core/internals/service-clients"
	"github.com/yomiAdenaike01/buzz-core/internals/services"
	"github.com/yomiAdenaike01/buzz-core/internals/store"
)

type ConnectState struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Token    string `json:"token"`
	PlayerId string `json:"playerId"`
	Id       string `json:"id"`
}

type Handlers struct {
	gameService         *services.GameService
	deckService         *services.DeckService
	notificationClient  *serviceClients.NotificationClient
	notificationChannel chan serviceClients.NotificationContent
}

var u = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

func NewHandlers(gameService *services.GameService, deckService *services.DeckService) *Handlers {
	return &Handlers{
		gameService: gameService,
		deckService: deckService,
	}
}

func (h *Handlers) toWSConnection(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	conn, err := u.Upgrade(w, r, r.Header)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

func getQueryStateParam(urlValues url.Values) (ConnectState, error) {
	state := urlValues.Get("state")
	var connectPayload ConnectState
	decoded, err := base64.StdEncoding.DecodeString(state)
	if err != nil {
		return connectPayload, nil
	}

	if err := json.Unmarshal(decoded, &connectPayload); err != nil {
		return connectPayload, nil
	}
	return connectPayload, nil
}

func (h *Handlers) HandleCreateDeck(w http.ResponseWriter, r *http.Request) {
	var req services.CreateDeckRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		responses.WriteErrResponse(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	result, err := h.deckService.CreateDeck(r.Context(), req)
	switch {
	case errors.Is(err, services.ErrInvalidDeckRequest):
		responses.WriteErrResponse(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, services.ErrBankNotIndexed):
		responses.WriteErrResponse(w, http.StatusServiceUnavailable, err.Error())
		return
	case err != nil:
		log.Printf("[handlers.HandleCreateDeck] failed err=%v", err)
		responses.WriteErrResponse(w, http.StatusInternalServerError, "failed to create deck")
		return
	}
	log.Printf("[handlers.HandleCreateDeck] deck=%s cached=%t similarity=%.3f", result.DeckId, result.Cached, result.Similarity)
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("[handlers.HandleCreateDeck] failed to write response err=%v", err)
	}
}
func (h *Handlers) HandleConnectToGame(w http.ResponseWriter, r *http.Request) {
	stateQuery := r.URL.Query().Get("state")
	state, err := getQueryStateParam(r.URL.Query())
	if err != nil {
		responses.WriteErrResponse(w, http.StatusBadRequest, fmt.Sprintf("failed to parse state=%s", stateQuery))
		return
	}

	if state.Id == "" && state.Code == "" {
		responses.WriteErrResponse(w, http.StatusBadRequest, "required params, code or game id are required")
		return
	}

	log.Printf("[handlers.HandleConnectToGame] Attempting to connect to game=%s", state.Id)
	var gameInstance *game.Game

	if state.Id != "" {
		gameInstance = h.gameService.FindGameById(state.Id)
	}
	if state.Code != "" {
		gameInstance = h.gameService.FindGameByShortCode(state.Code)
	}

	log.Printf("[handlers.HandleConnectToGame] Found game by id=%s", state.Id)

	if gameInstance == nil {
		responses.WriteErrResponse(w, http.StatusNotFound, "failed to find game")
		return
	}

	conn, err := h.toWSConnection(w, r)
	if err != nil {
		responses.WriteErrResponse(w, http.StatusInternalServerError, fmt.Sprintf("failed to establish a connection reason=%s", err.Error()))
		return
	}

	gameInstance.CreatePlayer(game.BaseNewPlayerInput{
		Connection: conn,
		PlayerDetails: game.PlayerDetails{
			Id:                state.PlayerId,
			Name:              state.Name,
			NotificationToken: state.Token,
		},
	})
}

func (h *Handlers) HandleCreateGame(w http.ResponseWriter, r *http.Request) {
	log.Println("[handlers.HandleCreateGame] Attempting to create game...")
	// posts, err := h.gameService.GetRedditPosts()
	// if err != nil {
	// 	log.Printf("Failed to get reddit posts err=%s", err.Error())
	// }
	// log.Printf("Posts =%v", posts)

	var createGameInput struct {
		Name   string `json:"name"`
		DeckId string `json:"deckId"` // optional: empty = default mix
	}
	if err := json.NewDecoder(r.Body).Decode(&createGameInput); err != nil {
		responses.WriteErrResponse(w, http.StatusBadRequest, "failed to parse input")
		return
	}
	log.Printf("[handlers.HandleCreateGame] Creating game name=%s deck=%s", createGameInput.Name, createGameInput.DeckId)
	playerId := uuid.NewString()
	gameInstance, err := h.gameService.CreateGame(r.Context(), game.NewGameInput{
		Name:    createGameInput.Name,
		OwnerId: playerId,
	}, createGameInput.DeckId)
	if errors.Is(err, store.ErrDeckNotFound) {
		responses.WriteErrResponse(w, http.StatusNotFound, "deck not found")
		return
	}
	if err != nil {
		log.Printf("[handlers.HandleCreateGame] failed err=%v", err)
		responses.WriteErrResponse(w, http.StatusInternalServerError, "failed to create game")
		return
	}
	responses.WriteJSON(w, map[string]any{
		"id":  gameInstance.Id,
		"pid": playerId,
	})

}

func (h *Handlers) HandleGetPrompts(w http.ResponseWriter, r *http.Request) {
	questions := h.gameService.GetQuestions()
	rawQuestions, err := json.Marshal(questions)
	if err != nil {
		responses.WriteErrResponse(w, http.StatusInternalServerError, "failed to marshal questions")
		return
	}
	w.Header().Add("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(rawQuestions)
}

func (h *Handlers) HandleHealtchCheck(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "ok")
}
