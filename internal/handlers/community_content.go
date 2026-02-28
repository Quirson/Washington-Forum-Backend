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

type CommunityContentHandler struct {
	DB *sql.DB
}

// discord_role_id do Content Creator (do teu print)
const ContentCreatorDiscordRoleID = "1437406963427311626"

type perms struct {
	IsStaff          bool
	IsContentCreator bool
}

func (h *CommunityContentHandler) getPerms(userID uuid.UUID) (perms, error) {
	var p perms

	// STAFF = qualquer role com is_staff=true
	if err := h.DB.QueryRow(`
		SELECT EXISTS(
			SELECT 1
			FROM user_discord_roles udr
			JOIN discord_roles dr ON dr.id = udr.role_id
			WHERE udr.user_id = $1
			  AND dr.is_staff = true
		)
	`, userID).Scan(&p.IsStaff); err != nil {
		return p, err
	}

	// CONTENT CREATOR = role específica pelo discord_role_id
	if err := h.DB.QueryRow(`
		SELECT EXISTS(
			SELECT 1
			FROM user_discord_roles udr
			JOIN discord_roles dr ON dr.id = udr.role_id
			WHERE udr.user_id = $1
			  AND dr.discord_role_id = $2
		)
	`, userID, ContentCreatorDiscordRoleID).Scan(&p.IsContentCreator); err != nil {
		return p, err
	}

	return p, nil
}

// GET /api/v1/home/content (PUBLIC)
func (h *CommunityContentHandler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	rows, err := h.DB.Query(`
		SELECT 
			t.id::text,
			t.title,
			t.content,
			COALESCE(t.image_url,'') as image_url,
			COALESCE(t.embed_url,'') as embed_url,
			COALESCE(t.embed_provider,'') as embed_provider,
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

		WHERE c.slug = 'content'
		  AND t.is_hidden = false
		ORDER BY t.created_at DESC
		LIMIT 30
	`)
	if err != nil {
		respondError(w, "Error fetching community content", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var items []map[string]any
	for rows.Next() {
		var (
			id, title, content, imageURL, embedURL, embedProvider string
			createdAt                                             time.Time
			authorID, username, avatarURL, highestRole, roleColor string
		)

		if err := rows.Scan(
			&id, &title, &content, &imageURL, &embedURL, &embedProvider, &createdAt,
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

// POST /api/v1/home/content (PROTECTED)
func (h *CommunityContentHandler) Create(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	userID := r.Context().Value("user_id").(uuid.UUID)

	p, err := h.getPerms(userID)
	if err != nil {
		respondError(w, "Auth error", http.StatusUnauthorized)
		return
	}

	if !p.IsStaff && !p.IsContentCreator {
		respondError(w, "Only Staff or Content Creators can post here", http.StatusForbidden)
		return
	}

	var body struct {
		Title    string `json:"title"`
		Content  string `json:"content"`
		ImageURL string `json:"image_url"`
		EmbedURL string `json:"embed_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		respondError(w, "Invalid body", http.StatusBadRequest)
		return
	}

	body.Title = strings.TrimSpace(body.Title)
	body.Content = strings.TrimSpace(body.Content)

	if body.Title == "" && body.Content == "" && strings.TrimSpace(body.ImageURL) == "" && strings.TrimSpace(body.EmbedURL) == "" {
		respondError(w, "Empty post", http.StatusBadRequest)
		return
	}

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
	if err := h.DB.QueryRow(`SELECT id FROM categories WHERE slug='content'`).Scan(&catID); err != nil {
		respondError(w, "Category content not found", http.StatusNotFound)
		return
	}

	id := uuid.New()
	_, err = h.DB.Exec(`
		INSERT INTO threads (id, title, content, author_id, category_id, image_url, embed_url, embed_provider, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NOW(),NOW())
	`, id, body.Title, body.Content, userID, catID, body.ImageURL, body.EmbedURL, provider)
	if err != nil {
		respondError(w, "Error creating post", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"id":      id.String(),
	})
}

// DELETE /api/v1/home/content/{id} (PROTECTED)
func (h *CommunityContentHandler) Delete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	userID := r.Context().Value("user_id").(uuid.UUID)
	postID := mux.Vars(r)["id"]

	p, err := h.getPerms(userID)
	if err != nil {
		respondError(w, "Auth error", http.StatusUnauthorized)
		return
	}

	var authorID *uuid.UUID
	if err := h.DB.QueryRow(`SELECT author_id FROM threads WHERE id=$1::uuid`, postID).Scan(&authorID); err != nil {
		respondError(w, "Post not found", http.StatusNotFound)
		return
	}

	// Staff apaga qualquer
	if p.IsStaff {
		_, _ = h.DB.Exec(`DELETE FROM threads WHERE id=$1::uuid`, postID)
		respondJSON(w, http.StatusOK, map[string]any{"success": true})
		return
	}

	// Content Creator só apaga o dele
	if p.IsContentCreator && authorID != nil && *authorID == userID {
		_, _ = h.DB.Exec(`DELETE FROM threads WHERE id=$1::uuid`, postID)
		respondJSON(w, http.StatusOK, map[string]any{"success": true})
		return
	}

	respondError(w, "Forbidden", http.StatusForbidden)
}
