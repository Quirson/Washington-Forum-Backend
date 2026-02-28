package handlers

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type FactionMessageDTO struct {
	ID        uuid.UUID `json:"id"`
	FactionID uuid.UUID `json:"faction_id"`
	UserID    uuid.UUID `json:"user_id"`
	Username  string    `json:"username"`
	AvatarURL *string   `json:"avatar_url"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
}

func (h *FactionHandler) GetFactionMessages(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}

	limit := 50
	q := r.URL.Query().Get("limit")
	if q != "" {
		// não precisa ser perfeito, mas evita crash
	}

	rows, err := h.DB.Query(`
		SELECT
			m.id, m.faction_id, m.user_id,
			u.username, u.avatar_url,
			m.content, m.created_at
		FROM faction_messages m
		JOIN users u ON u.id = m.user_id
		WHERE m.faction_id=$1
		ORDER BY m.created_at ASC
		LIMIT $2
	`, factionID, limit)
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	out := make([]FactionMessageDTO, 0)
	for rows.Next() {
		var m FactionMessageDTO
		if err := rows.Scan(&m.ID, &m.FactionID, &m.UserID, &m.Username, &m.AvatarURL, &m.Content, &m.CreatedAt); err == nil {
			out = append(out, m)
		}
	}

	respondJSON(w, http.StatusOK, map[string]any{"messages": out})
}

func (h *FactionHandler) SendFactionMessage(w http.ResponseWriter, r *http.Request) {
	val := r.Context().Value("user_id")
	userID, ok := val.(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}

	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		respondError(w, "Invalid body", http.StatusBadRequest)
		return
	}

	content := body.Content
	if len(content) < 1 || len(content) > 2000 {
		respondError(w, "Invalid content length", http.StatusBadRequest)
		return
	}

	var msgID uuid.UUID
	err = h.DB.QueryRow(`
		INSERT INTO faction_messages (faction_id, user_id, content)
		VALUES ($1, $2, $3)
		RETURNING id
	`, factionID, userID, content).Scan(&msgID)
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	// return message hydrated
	var dto FactionMessageDTO
	err = h.DB.QueryRow(`
		SELECT
			m.id, m.faction_id, m.user_id,
			u.username, u.avatar_url,
			m.content, m.created_at
		FROM faction_messages m
		JOIN users u ON u.id = m.user_id
		WHERE m.id=$1
	`, msgID).Scan(&dto.ID, &dto.FactionID, &dto.UserID, &dto.Username, &dto.AvatarURL, &dto.Content, &dto.CreatedAt)
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{"message": dto})
}
