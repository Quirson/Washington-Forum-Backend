package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type HomeUpdatesHandler struct {
	DB *sql.DB
}

const FounderDiscordRoleID = "1220894568200015982"
const ServerManagerDiscordRoleID = "1430281799518519464"

func (h *HomeUpdatesHandler) hasDiscordRole(userID uuid.UUID, discordRoleID string) (bool, error) {
	var ok bool
	err := h.DB.QueryRow(`
		SELECT EXISTS(
			SELECT 1
			FROM user_discord_roles udr
			JOIN discord_roles dr ON dr.id = udr.role_id
			WHERE udr.user_id = $1
			  AND dr.discord_role_id = $2
		)
	`, userID, discordRoleID).Scan(&ok)
	return ok, err
}

func (h *HomeUpdatesHandler) canManageUpdates(userID uuid.UUID) (bool, error) {
	f, err := h.hasDiscordRole(userID, FounderDiscordRoleID)
	if err != nil {
		return false, err
	}
	if f {
		return true, nil
	}
	sm, err := h.hasDiscordRole(userID, ServerManagerDiscordRoleID)
	if err != nil {
		return false, err
	}
	return sm, nil
}

// GET /api/v1/home/updates (PUBLIC)
func (h *HomeUpdatesHandler) List(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(`
		SELECT t.id::text, t.title, t.content, COALESCE(t.image_url,'') as image_url,
		       COALESCE(t.embed_url,'') as embed_url, COALESCE(t.embed_provider,'') as embed_provider,
		       t.is_pinned, t.created_at
		FROM threads t
		JOIN categories c ON c.id = t.category_id
		WHERE c.slug = 'updates'
		  AND t.is_hidden = false
		ORDER BY t.is_pinned DESC, t.created_at DESC
		LIMIT 20
	`)
	if err != nil {
		respondError(w, "Error fetching updates", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var items []map[string]any
	for rows.Next() {
		var (
			id, title, content, imageURL, embedURL, embedProvider string
			isPinned                                              bool
			createdAt                                             time.Time
		)
		if err := rows.Scan(&id, &title, &content, &imageURL, &embedURL, &embedProvider, &isPinned, &createdAt); err != nil {
			continue
		}

		items = append(items, map[string]any{
			"id":             id,
			"title":          title,
			"content":        content,
			"image_url":      imageURL,
			"embed_url":      embedURL,
			"embed_provider": embedProvider,
			"is_pinned":      isPinned,
			"created_at":     createdAt.Format("2006-01-02 15:04:05"),
		})
	}

	respondJSON(w, http.StatusOK, map[string]any{"success": true, "count": len(items), "items": items})
}

// POST /api/v1/home/updates (PROTECTED) -> Founder OR Server Manager
func (h *HomeUpdatesHandler) Create(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	ok, err := h.canManageUpdates(userID)
	if err != nil {
		respondError(w, "Auth error", http.StatusUnauthorized)
		return
	}
	if !ok {
		respondError(w, "Only Founder or Server Manager can post updates", http.StatusForbidden)
		return
	}

	var body struct {
		Title    string `json:"title"`
		Content  string `json:"content"`
		ImageURL string `json:"image_url"`
		EmbedURL string `json:"embed_url"`
		IsPinned bool   `json:"is_pinned"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		respondError(w, "Invalid body", http.StatusBadRequest)
		return
	}

	body.Title = strings.TrimSpace(body.Title)
	body.Content = strings.TrimSpace(body.Content)

	var provider string
	if strings.TrimSpace(body.EmbedURL) != "" {
		pv, ok := detectEmbedProvider(body.EmbedURL)
		if !ok {
			respondError(w, "Unsupported embed provider", http.StatusBadRequest)
			return
		}
		provider = pv
	}

	var catID uuid.UUID
	if err := h.DB.QueryRow(`SELECT id FROM categories WHERE slug='updates'`).Scan(&catID); err != nil {
		respondError(w, "Category updates not found", http.StatusNotFound)
		return
	}

	id := uuid.New()
	_, err = h.DB.Exec(`
		INSERT INTO threads (id, title, content, author_id, category_id, image_url, embed_url, embed_provider, is_pinned, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NOW(),NOW())
	`, id, body.Title, body.Content, userID, catID, body.ImageURL, body.EmbedURL, provider, body.IsPinned)
	if err != nil {
		respondError(w, "Error creating update", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusCreated, map[string]any{"success": true, "id": id.String()})
}

// DELETE /api/v1/home/updates/{id} (PROTECTED) -> Founder OR Server Manager
func (h *HomeUpdatesHandler) Delete(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	postID := mux.Vars(r)["id"]

	ok, err := h.canManageUpdates(userID)
	if err != nil {
		respondError(w, "Auth error", http.StatusUnauthorized)
		return
	}
	if !ok {
		respondError(w, "Forbidden", http.StatusForbidden)
		return
	}

	var slug string
	if err := h.DB.QueryRow(`
		SELECT c.slug
		FROM threads t
		JOIN categories c ON c.id = t.category_id
		WHERE t.id=$1::uuid
	`, postID).Scan(&slug); err != nil {
		respondError(w, "Post not found", http.StatusNotFound)
		return
	}

	if slug != "updates" {
		respondError(w, "Not an updates post", http.StatusBadRequest)
		return
	}

	_, _ = h.DB.Exec(`DELETE FROM threads WHERE id=$1::uuid`, postID)
	respondJSON(w, http.StatusOK, map[string]any{"success": true})
}
