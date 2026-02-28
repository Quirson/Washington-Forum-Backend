package notifications

import (
	"database/sql"

	"github.com/google/uuid"
)

func CreateNotification(db *sql.DB, userID uuid.UUID, notificationType, title, message string, relatedID *uuid.UUID, relatedType string) error {
	_, err := db.Exec(`
        INSERT INTO notifications (user_id, type, title, message, related_id, related_type)
        VALUES ($1, $2, $3, $4, $5, $6)
    `, userID, notificationType, title, message, relatedID, relatedType)
	return err
}
