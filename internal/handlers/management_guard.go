package handlers

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"

	"github.com/google/uuid"
)

func RequireManagementRole(db *sql.DB, minPriority int, allowedNames map[string]bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userIDVal := r.Context().Value("user_id")
			if userIDVal == nil {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Unauthorized"})
				return
			}

			// ✅ aceitar uuid.UUID (teu caso) ou string (fallback)
			var userID uuid.UUID
			switch v := userIDVal.(type) {
			case uuid.UUID:
				userID = v
			case string:
				parsed, err := uuid.Parse(v)
				if err != nil {
					w.WriteHeader(http.StatusUnauthorized)
					_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Invalid user_id"})
					return
				}
				userID = parsed
			default:
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Invalid user_id type"})
				return
			}

			var (
				roleName sql.NullString
				priority sql.NullInt64
				isStaff  sql.NullBool
				isBanned sql.NullBool
			)

			err := db.QueryRow(`
				SELECT
					COALESCE(dr.name, '') as name,
					COALESCE(dr.priority, 0) as priority,
					COALESCE(dr.is_staff, false) as is_staff,
					COALESCE(u.is_banned, false) as is_banned
				FROM users u
				LEFT JOIN LATERAL (
					SELECT dr2.name, dr2.priority, dr2.is_staff
					FROM user_discord_roles udr2
					JOIN discord_roles dr2 ON dr2.id = udr2.role_id
					WHERE udr2.user_id = u.id
					ORDER BY COALESCE(dr2.priority, 0) DESC
					LIMIT 1
				) dr ON true
				WHERE u.id = $1
			`, userID).Scan(&roleName, &priority, &isStaff, &isBanned)
			log.Printf("[AUTH] userID=%s role=%s priority=%d isStaff=%v isBanned=%v err=%v",
				userID, roleName, priority, isStaff, isBanned, err)

			if err != nil {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Forbidden"})
				return
			}

			if isBanned.Valid && isBanned.Bool {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Banned account"})
				return
			}

			if roleName.Valid && allowedNames[roleName.String] {
				next.ServeHTTP(w, r)
				return
			}

			if !isStaff.Valid || !isStaff.Bool || !priority.Valid || int(priority.Int64) < minPriority {
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error": "Insufficient permissions"})
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
