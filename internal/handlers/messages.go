// internal/handlers/messages.go
package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	_ "fmt"
	"log"
	"net/http"
	"net/url"
	"time"

	"forum-backend/internal/websocket"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type MessagesHandler struct {
	DB  *sql.DB
	Hub *websocket.Hub
}

// Helper: createConversation - CRIAR ESTE MÉTODO
func (h *MessagesHandler) createConversation(user1, user2 uuid.UUID) (uuid.UUID, error) {
	// Verificar se já existe conversa entre os dois
	var existingID string
	err := h.DB.QueryRow(`
		SELECT c.id::text
		FROM conversations c
		JOIN conversation_participants cp1 ON c.id = cp1.conversation_id
		JOIN conversation_participants cp2 ON c.id = cp2.conversation_id
		WHERE cp1.user_id = $1 AND cp2.user_id = $2
			AND c.is_group = false
		LIMIT 1
	`, user1, user2).Scan(&existingID)

	if err == nil && existingID != "" {
		return uuid.Parse(existingID)
	}

	// Criar nova conversa
	conversationID := uuid.New()
	tx, err := h.DB.Begin()
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback()

	// Criar conversa
	_, err = tx.Exec(`
		INSERT INTO conversations (id, is_group, created_at, updated_at)
		VALUES ($1, false, NOW(), NOW())
	`, conversationID)
	if err != nil {
		return uuid.Nil, err
	}

	// Adicionar participantes
	_, err = tx.Exec(`
		INSERT INTO conversation_participants (conversation_id, user_id, joined_at)
		VALUES ($1, $2, NOW()), ($1, $3, NOW())
	`, conversationID, user1, user2)
	if err != nil {
		return uuid.Nil, err
	}

	if err = tx.Commit(); err != nil {
		return uuid.Nil, err
	}

	return conversationID, nil
}

// GetConversations - Listar conversas do usuário (JÁ EXISTE)
// messages.go - ADICIONE ou CORRIJA ESTA FUNÇÃO:

func (h *MessagesHandler) GetConversations(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	log.Printf("📋 GetConversations for user: %s", userID)

	// Query para buscar conversas do usuário
	query := `
        SELECT 
            c.id::text,
            c.is_group,
            c.created_at,
            c.updated_at,
            -- Última mensagem
            (SELECT content FROM messages 
             WHERE conversation_id = c.id 
             ORDER BY created_at DESC LIMIT 1) as last_message_content,
            (SELECT created_at FROM messages 
             WHERE conversation_id = c.id 
             ORDER BY created_at DESC LIMIT 1) as last_message_at,
            -- Outro participante (para conversas 1-1)
            (SELECT u.username FROM users u
             JOIN conversation_participants cp ON u.id = cp.user_id
             WHERE cp.conversation_id = c.id 
               AND cp.user_id != $1
             LIMIT 1) as other_username,
            -- Contagem de mensagens não lidas
            (SELECT COUNT(*) FROM messages m
             WHERE m.conversation_id = c.id 
               AND m.sender_id != $1
               AND m.is_read = false) as unread_count,
            -- Total de participantes
            (SELECT COUNT(*) FROM conversation_participants 
             WHERE conversation_id = c.id) as participant_count
        FROM conversations c
        WHERE c.id IN (
            SELECT conversation_id FROM conversation_participants 
            WHERE user_id = $1
        )
        ORDER BY c.updated_at DESC
        LIMIT 50
    `

	rows, err := h.DB.Query(query, userID)
	if err != nil {
		log.Printf("❌ Database error in GetConversations: %v", err)
		http.Error(w, `{"success": false, "error": "Database error"}`, http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var conversations []map[string]interface{}
	for rows.Next() {
		var (
			id, lastMessageContent, otherUsername string
			isGroup                               bool
			createdAt, updatedAt, lastMessageAt   time.Time
			unreadCount, participantCount         int
		)

		err := rows.Scan(&id, &isGroup, &createdAt, &updatedAt,
			&lastMessageContent, &lastMessageAt, &otherUsername,
			&unreadCount, &participantCount)

		if err != nil {
			log.Printf("❌ Error scanning conversation: %v", err)
			continue
		}

		// Nome da conversa
		conversationName := otherUsername
		if conversationName == "" && isGroup {
			conversationName = "Group Chat"
		} else if conversationName == "" {
			conversationName = "Conversation"
		}

		// Avatar placeholder
		avatarURL := ""
		if otherUsername != "" && !isGroup {
			// Gerar avatar baseado nas iniciais
			avatarURL = fmt.Sprintf("https://ui-avatars.com/api/?name=%s&size=200&background=0ea5e9&color=fff",
				url.QueryEscape(otherUsername))
		}

		conversations = append(conversations, map[string]interface{}{
			"id":                id,
			"name":              conversationName,
			"is_group":          isGroup,
			"avatar_url":        avatarURL,
			"last_message":      lastMessageContent,
			"last_message_at":   lastMessageAt.Format(time.RFC3339),
			"unread_count":      unreadCount,
			"participant_count": participantCount,
			"created_at":        createdAt.Format(time.RFC3339),
			"updated_at":        updatedAt.Format(time.RFC3339),
		})
	}

	log.Printf("✅ Found %d conversations for user %s", len(conversations), userID)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":       true,
		"conversations": conversations,
		"count":         len(conversations),
	})
}

// GetMessages - Obter mensagens de uma conversa (JÁ EXISTE)
// messages.go - ADICIONE ESTA FUNÇÃO GetMessages

func (h *MessagesHandler) GetMessages(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	conversationID := vars["id"]

	log.Printf("📨 GetMessages - User: %s, Conversation: %s", userID, conversationID)

	// Verificar se usuário pertence à conversa
	var canAccess bool
	err := h.DB.QueryRow(`
        SELECT EXISTS(
            SELECT 1 FROM conversation_participants 
            WHERE conversation_id = $1::uuid AND user_id = $2
        )
    `, conversationID, userID).Scan(&canAccess)

	if err != nil || !canAccess {
		log.Printf("❌ Access denied for conversation %s", conversationID)
		http.Error(w, `{"success": false, "error": "Access denied"}`, http.StatusForbidden)
		return
	}

	// Buscar mensagens
	query := `
        SELECT 
            m.id::text,
            m.sender_id::text,
            u.username,
            COALESCE(u.avatar_url, '') as avatar_url,
            m.content,
            m.is_read,
            m.created_at,
            EXISTS(SELECT 1 FROM users WHERE id = m.sender_id AND avatar_url IS NOT NULL) as has_avatar
        FROM messages m
        JOIN users u ON m.sender_id = u.id
        WHERE m.conversation_id = $1::uuid
        ORDER BY m.created_at ASC
        LIMIT 100
    `

	rows, err := h.DB.Query(query, conversationID)
	if err != nil {
		log.Printf("❌ Database error: %v", err)
		http.Error(w, `{"success": false, "error": "Database error: `+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var messages []map[string]interface{}
	for rows.Next() {
		var (
			id, senderID, username, avatarURL, content string
			isRead                                     bool
			createdAt                                  time.Time
			hasAvatar                                  bool
		)

		err := rows.Scan(&id, &senderID, &username, &avatarURL, &content, &isRead, &createdAt, &hasAvatar)
		if err != nil {
			log.Printf("❌ Error scanning message: %v", err)
			continue
		}

		// Avatar final
		finalAvatar := avatarURL
		if finalAvatar == "" && hasAvatar {
			// Tentar construir URL do avatar se tiver
			finalAvatar = fmt.Sprintf("/uploads/avatars/%s.jpg", senderID)
		}

		isOwn := senderID == userID.String()

		messages = append(messages, map[string]interface{}{
			"id":              id,
			"conversation_id": conversationID,
			"sender_id":       senderID,
			"username":        username,
			"avatar_url":      finalAvatar,
			"content":         content,
			"is_read":         isRead,
			"created_at":      createdAt.Format(time.RFC3339),
			"is_own":          isOwn,
			"time_ago":        "recently",
		})
	}

	log.Printf("✅ Found %d messages for conversation %s", len(messages), conversationID)

	// Responder
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success":         true,
		"messages":        messages,
		"count":           len(messages),
		"conversation_id": conversationID,
	})
}

// SendMessage - Enviar mensagem (CORRIGIDO)
func (h *MessagesHandler) SendMessage(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	var data struct {
		ConversationID string `json:"conversation_id"`
		Content        string `json:"content"`
		ToUserID       string `json:"to_user_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		respondError(w, "Invalid request", http.StatusBadRequest)
		return
	}

	var conversationID uuid.UUID
	var err error

	// Criar nova conversa se necessário
	if data.ConversationID == "" && data.ToUserID != "" {
		toUserID, parseErr := uuid.Parse(data.ToUserID)
		if parseErr != nil {
			respondError(w, "Invalid user ID", http.StatusBadRequest)
			return
		}
		conversationID, err = h.createConversation(userID, toUserID)
		if err != nil {
			log.Printf("Error creating conversation: %v", err)
			respondError(w, "Error creating conversation", http.StatusInternalServerError)
			return
		}
	} else {
		conversationID, _ = uuid.Parse(data.ConversationID)
	}

	// Verificar se pode enviar
	var canSend bool
	h.DB.QueryRow(`
		SELECT EXISTS(
			SELECT 1 FROM conversation_participants 
			WHERE conversation_id = $1 AND user_id = $2
		)
	`, conversationID, userID).Scan(&canSend)

	if !canSend {
		respondError(w, "Not a participant", http.StatusForbidden)
		return
	}

	// Inserir mensagem
	messageID := uuid.New()
	createdAt := time.Now()

	_, err = h.DB.Exec(`
		INSERT INTO messages (id, conversation_id, sender_id, content, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`, messageID, conversationID, userID, data.Content, createdAt)

	if err != nil {
		log.Printf("Error sending message: %v", err)
		respondError(w, "Error sending message: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Atualizar timestamp da conversa
	h.DB.Exec("UPDATE conversations SET updated_at = $1 WHERE id = $2", createdAt, conversationID)

	// Enviar notificação em tempo real
	go h.notifyNewMessage(conversationID, userID, data.Content)

	// Buscar dados do remetente para resposta
	var senderUsername, senderAvatar string
	h.DB.QueryRow(`
		SELECT username, COALESCE(avatar_url, '') 
		FROM users WHERE id = $1
	`, userID).Scan(&senderUsername, &senderAvatar)

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": map[string]interface{}{
			"id":              messageID.String(),
			"conversation_id": conversationID.String(),
			"sender_id":       userID.String(),
			"username":        senderUsername,
			"avatar_url":      senderAvatar,
			"content":         data.Content,
			"is_read":         false,
			"created_at":      createdAt.Format(time.RFC3339),
			"is_own":          true,
			"time_ago":        "just now",
		},
	})
}

// Helper: notifyNewMessage - CRIAR ESTE MÉTODO
func (h *MessagesHandler) notifyNewMessage(conversationID, senderID uuid.UUID, content string) {
	if h.Hub == nil {
		log.Println("WebSocket Hub not initialized")
		return
	}

	// Buscar participantes da conversa
	rows, err := h.DB.Query(`
		SELECT user_id FROM conversation_participants 
		WHERE conversation_id = $1 AND user_id != $2
	`, conversationID, senderID)
	if err != nil {
		log.Printf("Error fetching participants: %v", err)
		return
	}
	defer rows.Close()

	var recipientIDs []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err == nil {
			recipientIDs = append(recipientIDs, id)
		}
	}

	// Buscar informações do remetente
	var senderUsername string
	h.DB.QueryRow("SELECT username FROM users WHERE id = $1", senderID).Scan(&senderUsername)

	// Enviar notificação para cada participante via WebSocket
	for _, recipientID := range recipientIDs {
		message := websocket.Message{
			Type: "new_message",
			Data: map[string]interface{}{
				"conversation_id": conversationID.String(),
				"sender_id":       senderID.String(),
				"sender_username": senderUsername,
				"content":         content,
				"timestamp":       time.Now().Format(time.RFC3339),
			},
			UserID: recipientID,
		}
		h.Hub.Broadcast <- message
	}
}

// HandleWebSocket - CORRIGIDO
func (h *MessagesHandler) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	// Use o upgrader do pacote websocket
	conn, err := websocket.Upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WebSocket upgrade error: %v", err)
		http.Error(w, "Could not open websocket connection", http.StatusBadRequest)
		return
	}

	client := &websocket.Client{
		ID:     uuid.New(),
		UserID: userID,
		Conn:   conn,
		Send:   make(chan []byte, 256),
	}

	h.Hub.Register <- client

	// Goroutine para escrever mensagens
	go func() {
		defer func() {
			h.Hub.Unregister <- client
			conn.Close()
		}()

		for {
			select {
			case message, ok := <-client.Send:
				if !ok {
					return
				}
				if err := conn.WriteMessage(websocket.TextMessage, message); err != nil {
					log.Printf("WebSocket write error: %v", err)
					return
				}
			}
		}
	}()

	// Goroutine para ler mensagens - VERSÃO SIMPLIFICADA
	go func() {
		defer func() {
			h.Hub.Unregister <- client
			conn.Close()
		}()

		for {
			messageType, message, err := conn.ReadMessage()
			if err != nil {
				// Erro de leitura, desconectar
				log.Printf("WebSocket read error: %v", err)
				break
			}

			// Processar apenas mensagens de texto
			if messageType == websocket.TextMessage {
				var msg map[string]interface{}
				if err := json.Unmarshal(message, &msg); err == nil {
					// Marcar mensagem como lida
					if msgType, ok := msg["type"].(string); ok && msgType == "mark_read" {
						if conversationID, ok := msg["conversation_id"].(string); ok {
							h.markMessagesAsRead(conversationID, userID)
						}
					}
				}
			}
		}
	}()
}

// Helper: markMessagesAsRead - CRIAR ESTE MÉTODO
func (h *MessagesHandler) markMessagesAsRead(conversationID string, userID uuid.UUID) {
	_, err := h.DB.Exec(`
		UPDATE messages 
		SET is_read = true 
		WHERE conversation_id = $1::uuid 
			AND sender_id != $2 
			AND is_read = false
	`, conversationID, userID)
	if err != nil {
		log.Printf("Error marking messages as read: %v", err)
	}
}

// Adicione também este endpoint para verificar conversa existente
func (h *MessagesHandler) CheckConversation(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	otherUserID := vars["user_id"]

	var conversationID string
	err := h.DB.QueryRow(`
		SELECT c.id::text
		FROM conversations c
		JOIN conversation_participants cp1 ON c.id = cp1.conversation_id
		JOIN conversation_participants cp2 ON c.id = cp2.conversation_id
		WHERE cp1.user_id = $1 AND cp2.user_id = $2
			AND c.is_group = false
		LIMIT 1
	`, userID, otherUserID).Scan(&conversationID)

	if err != nil {
		respondJSON(w, http.StatusOK, map[string]interface{}{
			"success": true,
			"exists":  false,
		})
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success":         true,
		"exists":          true,
		"conversation_id": conversationID,
	})
}
