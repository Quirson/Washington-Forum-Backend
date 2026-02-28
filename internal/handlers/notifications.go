package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"forum-backend/pkg/helpers"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type NotificationHandler struct {
	DB *sql.DB
}

// GetNotifications - Obter notificações do usuário
func (h *NotificationHandler) GetNotifications(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	query := r.URL.Query()

	unreadOnly := query.Get("unread") == "true"
	page, _ := strconv.Atoi(query.Get("page"))
	limit, _ := strconv.Atoi(query.Get("limit"))

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit

	// Construir query
	sqlQuery := `
        SELECT id, type, title, message, data, is_read, related_id, related_type, created_at
        FROM notifications
        WHERE user_id = $1
    `

	params := []interface{}{userID}
	paramCount := 2

	if unreadOnly {
		sqlQuery += fmt.Sprintf(" AND is_read = false")
	}

	sqlQuery += " ORDER BY created_at DESC"

	// Contar total
	countQuery := "SELECT COUNT(*) " + sqlQuery[strings.Index(sqlQuery, "FROM"):]
	var total int
	h.DB.QueryRow(countQuery, params...).Scan(&total)

	// Adicionar paginação
	sqlQuery += fmt.Sprintf(" LIMIT $%d OFFSET $%d", paramCount, paramCount+1)
	params = append(params, limit, offset)

	rows, err := h.DB.Query(sqlQuery, params...)
	if err != nil {
		respondError(w, "Erro ao buscar notificações", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var notifications []map[string]interface{}
	for rows.Next() {
		var notification struct {
			ID          uuid.UUID       `json:"id"`
			Type        string          `json:"type"`
			Title       string          `json:"title"`
			Message     string          `json:"message"`
			Data        json.RawMessage `json:"data"`
			IsRead      bool            `json:"is_read"`
			RelatedID   *uuid.UUID      `json:"related_id"`
			RelatedType string          `json:"related_type"`
			CreatedAt   time.Time       `json:"created_at"`
		}

		err := rows.Scan(&notification.ID, &notification.Type, &notification.Title,
			&notification.Message, &notification.Data, &notification.IsRead,
			&notification.RelatedID, &notification.RelatedType, &notification.CreatedAt)
		if err != nil {
			continue
		}

		// Parse data
		var data map[string]interface{}
		if len(notification.Data) > 0 {
			json.Unmarshal(notification.Data, &data)
		}

		// Determinar ícone baseado no tipo
		icon := getNotificationIcon(notification.Type)

		notifications = append(notifications, map[string]interface{}{
			"id":           notification.ID.String(),
			"type":         notification.Type,
			"title":        notification.Title,
			"message":      notification.Message,
			"data":         data,
			"is_read":      notification.IsRead,
			"related_id":   notification.RelatedID,
			"related_type": notification.RelatedType,
			"icon":         icon,
			"created_at":   notification.CreatedAt.Format("2006-01-02 15:04:05"),
			"created_ago":  helpers.TimeSince(notification.CreatedAt),
			"url":          getNotificationURL(notification.Type, notification.RelatedID, notification.RelatedType),
		})
	}

	// Obter estatísticas
	var unreadCount int
	h.DB.QueryRow("SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND is_read = false", userID).
		Scan(&unreadCount)

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success":       true,
		"notifications": notifications,
		"stats": map[string]interface{}{
			"total":       total,
			"unread":      unreadCount,
			"unread_only": unreadOnly,
		},
		"pagination": map[string]interface{}{
			"page":     page,
			"limit":    limit,
			"total":    total,
			"pages":    (total + limit - 1) / limit,
			"has_more": offset+len(notifications) < total,
		},
	})
}

// MarkAsRead - Marcar notificação como lida
func (h *NotificationHandler) MarkAsRead(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	notificationID := vars["id"]

	result, err := h.DB.Exec(`
        UPDATE notifications 
        SET is_read = true 
        WHERE id = $1::uuid AND user_id = $2
    `, notificationID, userID)

	if err != nil {
		respondError(w, "Erro ao marcar notificação", http.StatusInternalServerError)
		return
	}

	rows, _ := result.RowsAffected()
	if rows == 0 {
		respondError(w, "Notificação não encontrada", http.StatusNotFound)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Notificação marcada como lida",
	})
}

// MarkAllAsRead - Marcar todas como lidas
func (h *NotificationHandler) MarkAllAsRead(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	_, err := h.DB.Exec(`
        UPDATE notifications 
        SET is_read = true 
        WHERE user_id = $1 AND is_read = false
    `, userID)

	if err != nil {
		respondError(w, "Erro ao marcar notificações", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Todas as notificações foram marcadas como lidas",
	})
}

// DeleteNotification - Deletar notificação
func (h *NotificationHandler) DeleteNotification(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	notificationID := vars["id"]

	result, err := h.DB.Exec(`
        DELETE FROM notifications 
        WHERE id = $1::uuid AND user_id = $2
    `, notificationID, userID)

	if err != nil {
		respondError(w, "Erro ao deletar notificação", http.StatusInternalServerError)
		return
	}

	rows, _ := result.RowsAffected()
	if rows == 0 {
		respondError(w, "Notificação não encontrada", http.StatusNotFound)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Notificação deletada",
	})
}

// Helper functions
func getNotificationIcon(notificationType string) string {
	icons := map[string]string{
		"thread_reply":    "💬",
		"reply_reply":     "↩️",
		"thread_like":     "❤️",
		"follow":          "👤",
		"faction_join":    "🎉",
		"faction_leave":   "👋",
		"rank_update":     "⭐",
		"form_submission": "📋",
		"form_review":     "✅",
		"ban_appeal":      "⚠️",
		"report":          "🚨",
		"announcement":    "📢",
		"system":          "⚙️",
		"message":         "✉️",
	}

	if icon, ok := icons[notificationType]; ok {
		return icon
	}
	return "🔔"
}

// Função para criar notificação genérica
func (h *NotificationHandler) CreateNotification(userID uuid.UUID, notificationType, title, message string, relatedID *uuid.UUID, relatedType string) error {
	_, err := h.DB.Exec(`
		INSERT INTO notifications (user_id, type, title, message, related_id, related_type)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, userID, notificationType, title, message, relatedID, relatedType)
	return err
}

func getNotificationURL(notificationType string, relatedID *uuid.UUID, relatedType string) string {
	if relatedID == nil {
		return ""
	}

	switch relatedType {
	case "thread":
		return fmt.Sprintf("/forum/threads/%s", relatedID)
	case "user":
		return fmt.Sprintf("/users/%s", relatedID)
	case "faction":
		return fmt.Sprintf("/factions/%s", relatedID)
	case "form_submission":
		return fmt.Sprintf("/applications/submissions/%s", relatedID)
	default:
		return ""
	}
}
