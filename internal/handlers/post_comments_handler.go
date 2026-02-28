package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type PostCommentsHandler struct {
	DB *sql.DB
}

func NewPostCommentsHandler(db *sql.DB) *PostCommentsHandler {
	return &PostCommentsHandler{DB: db}
}

func (h *PostCommentsHandler) ListComments(w http.ResponseWriter, r *http.Request) {
	postID := mux.Vars(r)["id"]

	rows, err := h.DB.Query(`
		SELECT
			c.id::text,
			c.post_id::text,
			COALESCE(c.author_id::text,'') as user_id,
			c.content,
			c.created_at,
			COALESCE(u.username,'Unknown') as username,
			COALESCE(u.avatar_url,'') as avatar_url
		FROM post_comments c
		LEFT JOIN users u ON u.id = c.author_id
		WHERE c.post_id = $1::uuid
		ORDER BY c.created_at ASC
	`, postID)

	if err != nil {
		respondError(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer rows.Close()

	type author struct {
		ID        string `json:"id"`
		Username  string `json:"username"`
		AvatarURL string `json:"avatar_url"`
	}

	type item struct {
		ID        string `json:"id"`
		PostID    string `json:"post_id"`
		UserID    string `json:"user_id"`
		Content   string `json:"content"`
		CreatedAt string `json:"created_at"`
		Author    author `json:"author"`
	}

	out := []item{}
	for rows.Next() {
		var it item
		var created time.Time
		var username, avatar string

		if err := rows.Scan(&it.ID, &it.PostID, &it.UserID, &it.Content, &created, &username, &avatar); err != nil {
			continue
		}

		it.CreatedAt = created.Format(time.RFC3339)
		it.Author = author{ID: it.UserID, Username: username, AvatarURL: avatar}
		out = append(out, it)
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success":  true,
		"comments": out,
	})
}

func (h *PostCommentsHandler) CreateComment(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	postID := mux.Vars(r)["id"]

	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Content == "" {
		respondError(w, "Invalid content", http.StatusBadRequest)
		return
	}

	var id uuid.UUID
	err := h.DB.QueryRow(`
		INSERT INTO post_comments (post_id, author_id, content)
		VALUES ($1::uuid,$2,$3)
		RETURNING id
	`, postID, userID, body.Content).Scan(&id)

	if err != nil {
		respondError(w, err.Error(), http.StatusBadRequest)
		return
	}

	// atualizar contador
	h.DB.Exec(`UPDATE posts SET comment_count = comment_count + 1 WHERE id = $1::uuid`, postID)

	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"id":      id.String(),
	})
}
