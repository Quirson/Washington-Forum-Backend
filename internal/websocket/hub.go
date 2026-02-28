package websocket

import (
	"encoding/json"
	"log"
	"sync"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type Client struct {
	ID     uuid.UUID
	UserID uuid.UUID
	Conn   *websocket.Conn
	Send   chan []byte
}

type Message struct {
	Type   string      `json:"type"`
	Data   interface{} `json:"data"`
	UserID uuid.UUID   `json:"user_id,omitempty"`
}

type Hub struct {
	Clients    map[uuid.UUID]*Client
	Broadcast  chan Message
	Register   chan *Client
	Unregister chan *Client
	mu         sync.RWMutex
}

var hub = &Hub{
	Clients:    make(map[uuid.UUID]*Client),
	Broadcast:  make(chan Message),
	Register:   make(chan *Client),
	Unregister: make(chan *Client),
}

func (h *Hub) Run() {
	for {
		select {
		case client := <-h.Register:
			h.mu.Lock()
			h.Clients[client.UserID] = client
			h.mu.Unlock()
			log.Printf("WebSocket client registered: %s", client.UserID)

		case client := <-h.Unregister:
			h.mu.Lock()
			if _, ok := h.Clients[client.UserID]; ok {
				delete(h.Clients, client.UserID)
				close(client.Send)
			}
			h.mu.Unlock()
			log.Printf("WebSocket client unregistered: %s", client.UserID)

		case message := <-h.Broadcast:
			h.mu.RLock()
			for userID, client := range h.Clients {
				// Enviar para usuários específicos ou broadcast
				if message.UserID == uuid.Nil || message.UserID == userID {
					select {
					case client.Send <- h.marshalMessage(message):
					default:
						close(client.Send)
						delete(h.Clients, userID)
					}
				}
			}
			h.mu.RUnlock()
		}
	}
}

func (h *Hub) marshalMessage(msg Message) []byte {
	data, _ := json.Marshal(msg)
	return data
}

func GetHub() *Hub {
	return hub
}
