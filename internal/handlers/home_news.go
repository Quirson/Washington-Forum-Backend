package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type HomeNewsHandler struct {
	DB *sql.DB
}

func (h *HomeNewsHandler) isStaff(userID uuid.UUID) (bool, error) {
	var ok bool
	err := h.DB.QueryRow(`
		SELECT EXISTS(
			SELECT 1
			FROM user_discord_roles udr
			JOIN discord_roles dr ON dr.id = udr.role_id
			WHERE udr.user_id = $1 AND dr.is_staff = true
		)
	`, userID).Scan(&ok)
	return ok, err
}

func (h *HomeNewsHandler) highestStaffPriority(userID uuid.UUID) (int, error) {
	var pr int
	err := h.DB.QueryRow(`
		SELECT COALESCE(MAX(dr.priority), 0)
		FROM user_discord_roles udr
		JOIN discord_roles dr ON dr.id = udr.role_id
		WHERE udr.user_id = $1 AND dr.is_staff = true
	`, userID).Scan(&pr)
	return pr, err
}

// GET /api/v1/home/news (PUBLIC)
func (h *HomeNewsHandler) List(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Query(`
		SELECT 
			t.id::text,
			t.title,
			t.content,
			COALESCE(t.image_url,'') as image_url,
			COALESCE(t.embed_url,'') as embed_url,
			COALESCE(t.embed_provider,'') as embed_provider,
			t.is_pinned,
			t.created_at,

			u.id::text as author_id,
			u.username,
			COALESCE(u.avatar_url,'') as avatar_url,

			COALESCE(hr.display_name,'Member') as highest_role,
			COALESCE(hr.color,'#808080') as role_color

		FROM threads t
		JOIN categories c ON c.id = t.category_id
		LEFT JOIN users u ON u.id = t.author_id

		LEFT JOIN LATERAL (
			SELECT dr.display_name, dr.color
			FROM user_discord_roles udr
			JOIN discord_roles dr ON dr.id = udr.role_id
			WHERE udr.user_id = u.id AND dr.is_staff = true
			ORDER BY dr.priority DESC
			LIMIT 1
		) hr ON true

		WHERE c.slug = 'news'
		  AND t.is_hidden = false
		ORDER BY t.is_pinned DESC, t.created_at DESC
		LIMIT 20
	`)
	if err != nil {
		respondError(w, "Error fetching news", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var items []map[string]any
	for rows.Next() {
		var (
			id, title, content, imageURL, embedURL, embedProvider string
			isPinned                                              bool
			createdAt                                             time.Time
			authorID, username, avatarURL, highestRole, roleColor string
		)

		if err := rows.Scan(
			&id, &title, &content, &imageURL, &embedURL, &embedProvider,
			&isPinned, &createdAt,
			&authorID, &username, &avatarURL, &highestRole, &roleColor,
		); err != nil {
			continue
		}

		if avatarURL == "" {
			colorHex := strings.TrimPrefix(roleColor, "#")
			if colorHex == "" {
				colorHex = "0ea5e9"
			}
			avatarURL = fmt.Sprintf(
				"https://ui-avatars.com/api/?name=%s&size=400&background=%s&color=fff",
				url.QueryEscape(username),
				colorHex,
			)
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
			"author": map[string]any{
				"id":           authorID,
				"username":     username,
				"avatar_url":   avatarURL,
				"highest_role": highestRole,
				"role_color":   roleColor,
			},
		})
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"count":   len(items),
		"items":   items,
	})
}

// POST /api/v1/home/news (PROTECTED)  -> Head of Staff+ (priority >= 850)
func (h *HomeNewsHandler) Create(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	pr, err := h.highestStaffPriority(userID)
	if err != nil {
		respondError(w, "Auth error", http.StatusUnauthorized)
		return
	}
	if pr < 850 {
		respondError(w, "Only Head of Staff and above can post news", http.StatusForbidden)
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
	if err := h.DB.QueryRow(`SELECT id FROM categories WHERE slug='news'`).Scan(&catID); err != nil {
		respondError(w, "Category news not found", http.StatusNotFound)
		return
	}

	id := uuid.New()
	_, err = h.DB.Exec(`
		INSERT INTO threads (id, title, content, author_id, category_id, image_url, embed_url, embed_provider, is_pinned, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NOW(),NOW())
	`, id, body.Title, body.Content, userID, catID, body.ImageURL, body.EmbedURL, provider, body.IsPinned)
	if err != nil {
		respondError(w, "Error creating news", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusCreated, map[string]any{"success": true, "id": id.String()})
}

// DELETE /api/v1/home/news/{id} (PROTECTED)
// Staff apaga qualquer. Autor pode apagar o próprio.
func (h *HomeNewsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	postID := mux.Vars(r)["id"]

	isStaff, err := h.isStaff(userID)
	if err != nil {
		respondError(w, "Auth error", http.StatusUnauthorized)
		return
	}

	var authorID *uuid.UUID
	var slug string
	if err := h.DB.QueryRow(`
		SELECT t.author_id, c.slug
		FROM threads t
		JOIN categories c ON c.id = t.category_id
		WHERE t.id = $1::uuid
	`, postID).Scan(&authorID, &slug); err != nil {
		respondError(w, "Post not found", http.StatusNotFound)
		return
	}

	if slug != "news" {
		respondError(w, "Not a news post", http.StatusBadRequest)
		return
	}

	if isStaff || (authorID != nil && *authorID == userID) {
		_, _ = h.DB.Exec(`DELETE FROM threads WHERE id=$1::uuid`, postID)
		respondJSON(w, http.StatusOK, map[string]any{"success": true})
		return
	}

	respondError(w, "Forbidden", http.StatusForbidden)
}
