package handlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"

	"github.com/google/uuid"
	"github.com/yomiAdenaike01/buzz-core/internals/game"
	serviceClients "github.com/yomiAdenaike01/buzz-core/internals/service-clients"
	"github.com/yomiAdenaike01/buzz-core/internals/services"
	"github.com/yomiAdenaike01/buzz-core/internals/store"
	"github.com/yomiAdenaike01/buzz-core/internals/web"
)

type ConnectState struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Token    string `json:"token"`
	PlayerId string `json:"playerId"`
	Id       string `json:"id"`
	DeviceId string `json:"deviceId"`
}

type Handlers struct {
	lobby               *services.Lobby
	deckService         *services.DeckService
	notificationClient  *serviceClients.NotificationClient
	notificationChannel chan serviceClients.NotificationContent
}

func New(lobby *services.Lobby, deckService *services.DeckService) *Handlers {
	return &Handlers{
		lobby:       lobby,
		deckService: deckService,
	}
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

func (h *Handlers) NewDeck(w http.ResponseWriter, r *http.Request) {
	var req services.CreateDeckRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		web.Err(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	result, err := h.deckService.CreateDeck(r.Context(), req)
	switch {
	case errors.Is(err, services.ErrInvalidDeckRequest):
		web.Err(w, http.StatusBadRequest, err.Error())
		return
	case errors.Is(err, services.ErrBankNotIndexed):
		web.Err(w, http.StatusServiceUnavailable, err.Error())
		return
	case err != nil:
		log.Printf("[handlers.NewDeck] failed err=%v", err)
		web.Err(w, http.StatusInternalServerError, "failed to create deck")
		return
	}
	log.Printf("[handlers.NewDeck] deck=%s cached=%t similarity=%.3f", result.DeckId, result.Cached, result.Similarity)
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("[handlers.NewDeck] failed to write response err=%v", err)
	}
}
func (h *Handlers) Join(w http.ResponseWriter, r *http.Request) {
	stateQuery := r.URL.Query().Get("state")
	state, err := getQueryStateParam(r.URL.Query())
	if err != nil {
		web.Err(w, http.StatusBadRequest, fmt.Sprintf("failed to parse state=%s", stateQuery))
		return
	}

	if state.Id == "" && state.Code == "" {
		web.Err(w, http.StatusBadRequest, "required params, code or game id are required")
		return
	}

	log.Printf("[handlers.HandleConnectToGame] Attempting to connect to game=%s", state.Id)
	lobby := h.lobby.Find(services.FindLobbyInput{
		Id:   state.Id,
		Code: state.Code,
	})

	log.Printf("[handlers.HandleConnectToGame] Found game by id=%s", state.Id)

	if lobby == nil {
		web.Err(w, http.StatusNotFound, "failed to find game")
		return
	}

	conn, err := web.Upgrade(w, r)
	if err != nil {
		web.Err(w, http.StatusInternalServerError, fmt.Sprintf("failed to establish a connection reason=%s", err.Error()))
		return
	}

	_, ok := lobby.Connect(game.BaseNewPlayerInput{
		Connection: conn,
		Id:         state.PlayerId,
		Name:       state.Name,
		DeviceId:   state.DeviceId,
	})
	if !ok {
		web.Err(w, http.StatusBadRequest, "failed to add new player")
		return
	}
}

func (h *Handlers) NewGame(w http.ResponseWriter, r *http.Request) {
	log.Println("[handlers.HandleCreateGame] Attempting to create game...")
	// posts, err := h.lobby.GetRedditPosts()
	// if err != nil {
	// 	log.Printf("Failed to get reddit posts err=%s", err.Error())
	// }
	// log.Printf("Posts =%v", posts)

	var input struct {
		Name   string `json:"name"`
		DeckId string `json:"deckId"` // optional: empty = default mix
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		web.Err(w, http.StatusBadRequest, "failed to parse input")
		return
	}
	log.Printf("[handlers.HandleCreateGame] Creating game name=%s deck=%s", input.Name, input.DeckId)
	playerId := uuid.NewString()
	gameInstance, err := h.lobby.NewGame(context.Background(), game.NewGameInput{
		Name:    input.Name,
		OwnerId: playerId,
	}, input.DeckId)
	if errors.Is(err, store.ErrDeckNotFound) {
		web.Err(w, http.StatusNotFound, "deck not found")
		return
	}
	if err != nil {
		log.Printf("[handlers.HandleCreateGame] failed err=%v", err)
		web.Err(w, http.StatusInternalServerError, "failed to create game")
		return
	}
	web.JSON(w, map[string]any{
		"id":  gameInstance.Id,
		"pid": playerId,
	})

}

func (h *Handlers) HandleGetPrompts(w http.ResponseWriter, r *http.Request) {
	questions := h.lobby.GetQuestions()
	rawQuestions, err := json.Marshal(questions)
	if err != nil {
		web.Err(w, http.StatusInternalServerError, "failed to marshal questions")
		return
	}
	w.Header().Add("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(rawQuestions)
}

type reconnect struct {
	query url.Values
}

func (h *Handlers) Reconnect(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	playerId := query.Get("playerId")
	gameId := query.Get("id")
	playerType := query.Get("playerType")
	code := query.Get("code")
	deviceId := query.Get("deviceId")
	if code == "" && gameId == "" {
		web.Err(w, http.StatusBadRequest, "required properties are missing")
	}
	if playerId == "" || !slices.Contains([]string{"owner", "player"}, playerType) {
		web.Err(w, http.StatusBadRequest, "required properties are missing")
		return
	}
	game := h.lobby.Find(services.FindLobbyInput{
		Id:   gameId,
		Code: code,
	})
	if game == nil {
		web.Err(w, http.StatusNotFound, "game not found")
		return
	}
	players := game.GetPlayers()
	player, ok := players[playerId]
	if !ok {
		web.Err(w, http.StatusNotFound, "failed to find player in game")
		return
	}

	if player.DeviceId != deviceId {
		web.Err(w, http.StatusNotFound, "failed to find player in game")
		return
	}

	web.Ok(w, map[string]any{
		"code":      game.Shortcode,
		"player_id": playerId,
		"id":        game.Id,
		"role":      playerType,
		"name":      game.Name,
	})

}

func (h *Handlers) IsHealthy(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "ok")
}
