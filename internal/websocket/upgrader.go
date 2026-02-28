// internal/websocket/upgrader.go
package websocket

import (
	"net/http"

	"github.com/gorilla/websocket"
)

var Upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		// Em produção, defina origens permitidas!
		return true
	},
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
}

const (
	TextMessage = websocket.TextMessage
)
