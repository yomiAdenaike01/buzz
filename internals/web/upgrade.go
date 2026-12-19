package web


import (
	"net/http"

	"github.com/gorilla/websocket"
)
var u = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}
func Upgrade(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	conn, err := u.Upgrade(w, r, r.Header)
	if err != nil {
		return nil, err
	}
	return conn, nil
}
