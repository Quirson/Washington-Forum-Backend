// internal/handlers/announcements.go - VERSÃO CORRIGIDA
package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
)

type AnnouncementHandler struct {
	DB *sql.DB
}

// GetAnnouncements - Get all announcements
func (h *AnnouncementHandler) GetAnnouncements(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	query := `
		SELECT id, title, content, author_id, is_pinned, created_at, updated_at
		FROM announcements 
		WHERE is_published = true
		ORDER BY is_pinned DESC, created_at DESC
		LIMIT 20
	`

	rows, err := h.DB.Query(query)
	if err != nil {
		http.Error(w, `{"success": false, "error": "Error fetching announcements"}`, http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var announcements []map[string]interface{}
	for rows.Next() {
		var ann struct {
			ID        uuid.UUID `json:"id"`
			Title     string    `json:"title"`
			Content   string    `json:"content"`
			AuthorID  uuid.UUID `json:"author_id"`
			IsPinned  bool      `json:"is_pinned"`
			CreatedAt time.Time `json:"created_at"`
			UpdatedAt time.Time `json:"updated_at"`
		}

		err := rows.Scan(
			&ann.ID, &ann.Title, &ann.Content, &ann.AuthorID, &ann.IsPinned, &ann.CreatedAt, &ann.UpdatedAt,
		)
		if err != nil {
			continue
		}

		announcements = append(announcements, map[string]interface{}{
			"id":         ann.ID.String(),
			"title":      ann.Title,
			"content":    ann.Content,
			"author_id":  ann.AuthorID.String(),
			"is_pinned":  ann.IsPinned,
			"created_at": ann.CreatedAt.Format("2006-01-02 15:04:05"),
			"updated_at": ann.UpdatedAt.Format("2006-01-02 15:04:05"),
		})
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success":       true,
		"announcements": announcements,
	})
}

// CreateAnnouncement - Create new announcement
func (h *AnnouncementHandler) CreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	var data struct {
		Title    string `json:"title"`
		Content  string `json:"content"`
		IsPinned bool   `json:"is_pinned"`
	}

	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		http.Error(w, `{"success": false, "error": "Invalid request body"}`, http.StatusBadRequest)
		return
	}

	query := `
		INSERT INTO announcements (id, title, content, author_id, is_pinned, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW(), NOW())
		RETURNING id, title, content, author_id, is_pinned, created_at, updated_at
	`

	annID := uuid.New()
	var announcement struct {
		ID        uuid.UUID `json:"id"`
		Title     string    `json:"title"`
		Content   string    `json:"content"`
		AuthorID  uuid.UUID `json:"author_id"`
		IsPinned  bool      `json:"is_pinned"`
		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
	}

	err := h.DB.QueryRow(query,
		annID, data.Title, data.Content, userID, data.IsPinned,
	).Scan(
		&announcement.ID, &announcement.Title, &announcement.Content,
		&announcement.AuthorID, &announcement.IsPinned,
		&announcement.CreatedAt, &announcement.UpdatedAt,
	)

	if err != nil {
		http.Error(w, `{"success": false, "error": "Error creating announcement"}`, http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"success":      true,
		"message":      "Announcement created successfully",
		"announcement": announcement,
	})
}
