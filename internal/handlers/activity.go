// internal/handlers/activity.go - VERSÃO CORRIGIDA
package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	_ "github.com/google/uuid"
	_ "github.com/lib/pq"
)

type ActivityHandler struct {
	DB *sql.DB
}

// GetAllActivity - Versão SIMPLIFICADA que funciona
func (h *ActivityHandler) GetAllActivity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	limit, _ := strconv.Atoi(query.Get("limit"))
	activityType := query.Get("type")
	timeRange := query.Get("time_range")

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 50
	}
	offset := (page - 1) * limit

	// Query SIMPLIFICADA que funciona
	baseQuery := `
		-- THREADS
		SELECT 
			t.id::text,
			'thread' as type,
			'created' as action,
			'created a new thread' as description,
			t.author_id::text,
			u.username,
			COALESCE(u.avatar_url, '') as avatar_url,
			t.id::text as related_id,
			'thread' as related_type,
			t.title as related_title,
			'/api/v1/forum/threads/' || t.slug as related_url,
			t.created_at,
			json_build_object(
				'thread_id', t.id::text,
				'thread_title', t.title,
				'thread_slug', t.slug,
				'category_name', c.name
			)::text as metadata
		FROM threads t
		JOIN users u ON t.author_id = u.id
		JOIN categories c ON t.category_id = c.id
		WHERE t.is_hidden = false

		UNION ALL

		-- REPLIES
		SELECT 
			r.id::text,
			'reply' as type,
			'created' as action,
			'replied to a thread' as description,
			r.author_id::text,
			u.username,
			COALESCE(u.avatar_url, '') as avatar_url,
			r.thread_id::text as related_id,
			'thread' as related_type,
			t.title as related_title,
			'/api/v1/forum/threads/' || t.slug as related_url,
			r.created_at,
			json_build_object(
				'thread_id', t.id::text,
				'thread_title', t.title,
				'content_preview', LEFT(r.content, 100)
			)::text as metadata
		FROM replies r
		JOIN users u ON r.author_id = u.id
		JOIN threads t ON r.thread_id = t.id
		WHERE r.is_hidden = false

		UNION ALL
		SELECT 
			l.id::text,
			'like' as type,
			'liked' as action,
			'liked a thread' as description,
			l.user_id::text,
			u.username,
			COALESCE(u.avatar_url, '') as avatar_url,
			l.thread_id::text as related_id,
			'thread' as related_type,
			t.title as related_title,
			'/api/v1/forum/threads/' || t.slug as related_url,
			l.created_at,
			json_build_object(
				'thread_id', t.id::text
			)::text as metadata
		FROM likes l
		JOIN users u ON l.user_id = u.id
		JOIN threads t ON l.thread_id = t.id

		UNION ALL

		-- FOLLOWS
		SELECT 
			f.id::text,
			'follow' as type,
			'followed' as action,
			'started following' as description,
			f.follower_id::text,
			u.username,
			COALESCE(u.avatar_url, '') as avatar_url,
			f.following_id::text as related_id,
			'user' as related_type,
			u2.username as related_title,
			'/api/v1/users/' || f.following_id::text as related_url,
			f.created_at,
			json_build_object(
				'following_username', u2.username
			)::text as metadata
		FROM followers f
		JOIN users u ON f.follower_id = u.id
		JOIN users u2 ON f.following_id = u2.id
		WHERE u.is_banned = false AND u2.is_banned = false

		UNION ALL

		-- USER REGISTRATIONS
		SELECT 
			u.id::text,
			'user_register' as type,
			'joined' as action,
			'joined the community' as description,
			u.id::text,
			u.username,
			COALESCE(u.avatar_url, '') as avatar_url,
			u.id::text as related_id,
			'user' as related_type,
			u.username as related_title,
			'/api/v1/users/' || u.id::text as related_url,
			u.join_date as created_at,
			json_build_object(
				'user_id', u.id::text,
				'username', u.username
			)::text as metadata
		FROM users u
		WHERE u.is_banned = false
	`

	// Construir filtros
	whereClause := "WHERE 1=1"
	params := []interface{}{}
	paramCount := 1

	if activityType != "" && activityType != "all" {
		whereClause += " AND type = $" + strconv.Itoa(paramCount)
		params = append(params, activityType)
		paramCount++
	}

	if timeRange != "" && timeRange != "all" {
		var timeCondition string
		switch timeRange {
		case "today":
			timeCondition = "created_at >= CURRENT_DATE"
		case "week":
			timeCondition = "created_at >= CURRENT_DATE - INTERVAL '7 days'"
		case "month":
			timeCondition = "created_at >= CURRENT_DATE - INTERVAL '30 days'"
		}
		if timeCondition != "" {
			whereClause += " AND " + timeCondition
		}
	}

	// Query final
	finalQuery := fmt.Sprintf(`
		WITH all_activities AS (%s)
		SELECT * FROM all_activities
		%s
		ORDER BY created_at DESC
		LIMIT $%d OFFSET $%d
	`, baseQuery, whereClause, paramCount, paramCount+1)

	params = append(params, limit, offset)

	// Executar query
	rows, err := h.DB.Query(finalQuery, params...)
	if err != nil {
		// Log do erro para debug
		fmt.Printf("❌ Erro na query: %v\n", err)
		http.Error(w, `{"success": false, "error": "Database error: `+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var activities []map[string]interface{}
	for rows.Next() {
		var (
			id, typ, action, description, userID, username, avatarURL string
			relatedID, relatedType, relatedTitle, relatedURL          string
			createdAt                                                 time.Time
			metadataRaw                                               string
		)

		err := rows.Scan(&id, &typ, &action, &description, &userID, &username, &avatarURL,
			&relatedID, &relatedType, &relatedTitle, &relatedURL, &createdAt, &metadataRaw)
		if err != nil {
			fmt.Printf("❌ Erro no scan: %v\n", err)
			continue
		}

		// Parse metadata
		var metadata map[string]interface{}
		if metadataRaw != "" {
			json.Unmarshal([]byte(metadataRaw), &metadata)
		}

		// Avatar fallback
		if avatarURL == "" {
			// Gerar avatar baseado nas iniciais
			initials := ""
			if len(username) > 0 {
				initials = string(username[0])
				if len(username) > 1 && strings.Contains(username, " ") {
					parts := strings.Split(username, " ")
					if len(parts) > 1 {
						initials = string(parts[0][0]) + string(parts[1][0])
					}
				}
			}
			avatarURL = fmt.Sprintf("https://ui-avatars.com/api/?name=%s&size=200&background=0ea5e9&color=fff",
				strings.ToUpper(initials))
		}

		activities = append(activities, map[string]interface{}{
			"id":          id,
			"type":        typ,
			"action":      action,
			"description": description,
			"user": map[string]interface{}{
				"id":          userID,
				"username":    username,
				"avatar_url":  avatarURL,
				"profile_url": "/api/v1/users/" + userID,
			},
			"related": map[string]interface{}{
				"id":    relatedID,
				"type":  relatedType,
				"title": relatedTitle,
				"url":   relatedURL,
			},
			"created_at":  createdAt.Format(time.RFC3339),
			"created_ago": timeSince(createdAt),
			"metadata":    metadata,
		})
	}

	// Contar total
	countQuery := fmt.Sprintf(`
		WITH all_activities AS (%s)
		SELECT COUNT(*) FROM all_activities
		%s
	`, baseQuery, whereClause)

	var total int
	countParams := params[:len(params)-2] // Remover limit e offset
	err = h.DB.QueryRow(countQuery, countParams...).Scan(&total)
	if err != nil {
		total = len(activities)
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success":    true,
		"count":      len(activities),
		"total":      total,
		"page":       page,
		"limit":      limit,
		"pages":      (total + limit - 1) / limit,
		"has_more":   offset+len(activities) < total,
		"activities": activities,
		"filters": map[string]interface{}{
			"type":       activityType,
			"time_range": timeRange,
		},
	})
}

// GetActivityStats - Versão SIMPLIFICADA
func (h *ActivityHandler) GetActivityStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	stats := map[string]interface{}{}

	// Estatísticas básicas
	var totalUsers, totalThreads, totalReplies, totalLikes, onlineNow int
	h.DB.QueryRow("SELECT COUNT(*) FROM users WHERE is_banned = false").Scan(&totalUsers)
	h.DB.QueryRow("SELECT COUNT(*) FROM threads WHERE is_hidden = false").Scan(&totalThreads)
	h.DB.QueryRow("SELECT COUNT(*) FROM replies WHERE is_hidden = false").Scan(&totalReplies)
	h.DB.QueryRow("SELECT COUNT(*) FROM likes").Scan(&totalLikes)
	h.DB.QueryRow("SELECT COUNT(*) FROM users WHERE last_seen >= NOW() - INTERVAL '5 minutes' AND is_banned = false").Scan(&onlineNow)

	// Atividade hoje
	var activityToday int
	h.DB.QueryRow(`
		SELECT COUNT(*) FROM (
			SELECT id FROM threads WHERE created_at >= CURRENT_DATE
			UNION ALL
			SELECT id FROM replies WHERE created_at >= CURRENT_DATE
			UNION ALL
			SELECT id FROM likes WHERE created_at >= CURRENT_DATE
		) activity
	`).Scan(&activityToday)

	// Atividade por tipo (última semana)
	activityTypes := []struct {
		Type  string `json:"type"`
		Count int    `json:"count"`
	}{
		{"threads", 0},
		{"replies", 0},
		{"likes", 0},
		{"follows", 0},
		{"registrations", 0},
	}

	for i, activityType := range activityTypes {
		var query string
		switch activityType.Type {
		case "threads":
			query = "SELECT COUNT(*) FROM threads WHERE created_at >= NOW() - INTERVAL '7 days' AND is_hidden = false"
		case "replies":
			query = "SELECT COUNT(*) FROM replies WHERE created_at >= NOW() - INTERVAL '7 days' AND is_hidden = false"
		case "likes":
			query = "SELECT COUNT(*) FROM likes WHERE created_at >= NOW() - INTERVAL '7 days'"
		case "follows":
			query = "SELECT COUNT(*) FROM followers WHERE created_at >= NOW() - INTERVAL '7 days'"
		case "registrations":
			query = "SELECT COUNT(*) FROM users WHERE join_date >= NOW() - INTERVAL '7 days' AND is_banned = false"
		}
		h.DB.QueryRow(query).Scan(&activityTypes[i].Count)
	}

	// Top 5 usuários ativos (última semana)
	type TopUser struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Avatar   string `json:"avatar_url"`
		Score    int    `json:"score"`
	}

	topUsers := []TopUser{}
	rows, err := h.DB.Query(`
		SELECT 
			u.id::text, 
			u.username, 
			COALESCE(u.avatar_url, ''),
			(COUNT(DISTINCT t.id) * 3 + COUNT(DISTINCT r.id) * 2 + COUNT(DISTINCT l.id)) as score
		FROM users u
		LEFT JOIN threads t ON u.id = t.author_id AND t.created_at >= NOW() - INTERVAL '7 days'
		LEFT JOIN replies r ON u.id = r.author_id AND r.created_at >= NOW() - INTERVAL '7 days'
		LEFT JOIN likes l ON u.id = l.user_id AND l.created_at >= NOW() - INTERVAL '7 days'
		WHERE u.is_banned = false
		GROUP BY u.id, u.username, u.avatar_url
		HAVING (COUNT(DISTINCT t.id) + COUNT(DISTINCT r.id) + COUNT(DISTINCT l.id)) > 0
		ORDER BY score DESC
		LIMIT 5
	`)

	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var user TopUser
			rows.Scan(&user.ID, &user.Username, &user.Avatar, &user.Score)
			topUsers = append(topUsers, user)
		}
	}

	stats = map[string]interface{}{
		"general_stats": map[string]interface{}{
			"total_users":    totalUsers,
			"total_threads":  totalThreads,
			"total_replies":  totalReplies,
			"total_likes":    totalLikes,
			"online_now":     onlineNow,
			"activity_today": activityToday,
		},
		"activity_counts": activityTypes,
		"top_users":       topUsers,
		"updated_at":      time.Now().Format(time.RFC3339),
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"stats":   stats,
	})
}

// GetFactionApplicationActivity - Retorna applications como atividade
func (h *ActivityHandler) GetFactionApplicationActivity(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 && parsed <= 200 {
			limit = parsed
		}
	}

	factionID := r.URL.Query().Get("faction_id")
	status := r.URL.Query().Get("status") // pending, accepted, rejected

	query := `
		SELECT 
			a.id::text,
			a.faction_id::text,
			a.user_id::text,
			u.username,
			u.avatar_url,
			f.name as faction_name,
			f.tag as faction_tag,
			f.color as faction_color,
			a.status,
			a.created_at,
			a.reviewed_at,
			ru.username as reviewed_by_username
		FROM faction_applications a
		JOIN users u ON u.id = a.user_id
		JOIN factions f ON f.id = a.faction_id
		LEFT JOIN users ru ON ru.id = CAST(a.reviewed_by AS uuid)
		WHERE 1=1
	`

	args := []interface{}{}
	argCount := 1

	if factionID != "" {
		query += fmt.Sprintf(" AND a.faction_id = $%d", argCount)
		args = append(args, factionID)
		argCount++
	}

	if status != "" {
		query += fmt.Sprintf(" AND a.status = $%d", argCount)
		args = append(args, status)
		argCount++
	}

	query += fmt.Sprintf(" ORDER BY a.created_at DESC LIMIT $%d", argCount)
	args = append(args, limit)

	rows, err := h.DB.Query(query, args...)
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type AppActivity struct {
		ID                 string     `json:"id"`
		FactionID          string     `json:"faction_id"`
		UserID             string     `json:"user_id"`
		Username           string     `json:"username"`
		AvatarURL          *string    `json:"avatar_url"`
		FactionName        string     `json:"faction_name"`
		FactionTag         string     `json:"faction_tag"`
		FactionColor       *string    `json:"faction_color"`
		Status             string     `json:"status"`
		CreatedAt          time.Time  `json:"created_at"`
		ReviewedAt         *time.Time `json:"reviewed_at"`
		ReviewedByUsername *string    `json:"reviewed_by_username"`
	}

	activities := make([]AppActivity, 0)

	for rows.Next() {
		var act AppActivity
		if err := rows.Scan(
			&act.ID, &act.FactionID, &act.UserID,
			&act.Username, &act.AvatarURL,
			&act.FactionName, &act.FactionTag, &act.FactionColor,
			&act.Status,
			&act.CreatedAt, &act.ReviewedAt, &act.ReviewedByUsername,
		); err == nil {
			activities = append(activities, act)
		}
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success":      true,
		"applications": activities,
		"count":        len(activities),
	})
}
