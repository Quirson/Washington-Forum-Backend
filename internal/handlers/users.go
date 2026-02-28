package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"forum-backend/pkg/helpers"
	"log"
	"net/http"
	"net/url" // ADICIONE ESTE
	"strconv"
	"strings"
	"time"

	"forum-backend/pkg/notifications"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"golang.org/x/crypto/bcrypt"
)

type UserHandler struct {
	DB *sql.DB
}

// ============================
// PUBLIC PROFILE ENDPOINTS
// ============================

// GetUserProfile - VERSÃO FINAL QUE FUNCIONA
func (h *UserHandler) GetUserProfile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	vars := mux.Vars(r)
	identifier := vars["id"]

	log.Printf("📱 GetUserProfile for: %s", identifier)

	// ============ QUERY QUE REALMENTE FUNCIONA ============
	// Usamos a MESMA lógica do endpoint /staff
	query := `
        SELECT 
            u.id::text,
            u.username,
            COALESCE(u.avatar_url, '') as avatar_url,
            COALESCE(u.discord_id, '') as discord_id,
            COALESCE(u.discord_username, '') as discord_username,
            COALESCE(u.discord_avatar, '') as discord_avatar,
            COALESCE(u.samp_name, '') as samp_name,
            COALESCE(u.samp_faction, '') as samp_faction,
            COALESCE(u.samp_rank, '') as samp_rank,
            u.total_posts,
            u.total_likes,
            u.total_followers,
            COALESCE(u.total_following, 0) as total_following,
            u.join_date,
            u.last_seen,
            u.is_banned,
            COALESCE(u.ban_reason, '') as ban_reason,
            u.banned_until,
            u.created_at,
            u.updated_at,
            COALESCE(dr.display_name, 'Member') as highest_role,
            COALESCE(dr.color, '#808080') as role_color,
            COALESCE(dr.priority, 1) as role_priority,
            u.is_staff_member
        FROM users u
        LEFT JOIN user_discord_roles udr ON u.id = udr.user_id
        LEFT JOIN discord_roles dr ON udr.role_id = dr.id
        WHERE (u.id::text = $1 OR u.username = $1 OR u.samp_name = $1)
        ORDER BY COALESCE(dr.priority, 1) DESC
        LIMIT 1
    `

	var user struct {
		ID              string     `json:"id"`
		Username        string     `json:"username"`
		AvatarURL       string     `json:"avatar_url"`
		DiscordID       string     `json:"discord_id"`
		DiscordUsername string     `json:"discord_username"`
		DiscordAvatar   string     `json:"discord_avatar"`
		SAMPName        string     `json:"samp_name"`
		SAMPFaction     string     `json:"samp_faction"`
		SAMPRank        string     `json:"samp_rank"`
		TotalPosts      int        `json:"total_posts"`
		TotalLikes      int        `json:"total_likes"`
		TotalFollowers  int        `json:"total_followers"`
		TotalFollowing  int        `json:"total_following"`
		JoinDate        time.Time  `json:"join_date"`
		LastSeen        time.Time  `json:"last_seen"`
		IsBanned        bool       `json:"is_banned"`
		BanReason       string     `json:"ban_reason"`
		BannedUntil     *time.Time `json:"banned_until"`
		CreatedAt       time.Time  `json:"created_at"`
		UpdatedAt       time.Time  `json:"updated_at"`
		HighestRole     string     `json:"highest_role"`
		RoleColor       string     `json:"role_color"`
		RolePriority    int        `json:"role_priority"`
		IsStaffMember   bool       `json:"is_staff_member"`
	}

	row := h.DB.QueryRow(query, identifier)
	err := row.Scan(
		&user.ID, &user.Username, &user.AvatarURL,
		&user.DiscordID, &user.DiscordUsername, &user.DiscordAvatar,
		&user.SAMPName, &user.SAMPFaction, &user.SAMPRank,
		&user.TotalPosts, &user.TotalLikes, &user.TotalFollowers, &user.TotalFollowing,
		&user.JoinDate, &user.LastSeen, &user.IsBanned, &user.BanReason, &user.BannedUntil,
		&user.CreatedAt, &user.UpdatedAt,
		&user.HighestRole, &user.RoleColor, &user.RolePriority, &user.IsStaffMember,
	)

	if err != nil {
		log.Printf("❌ User not found: %v", err)
		http.Error(w, `{"success": false, "error": "User not found"}`, http.StatusNotFound)
		return
	}

	// ============ BUSCAR TODAS AS ROLES SEPARADAMENTE ============
	rolesQuery := `
			SELECT 
				dr.id,
				COALESCE(dr.display_name, dr.name, 'Member') as display_name,
				COALESCE(dr.color, '#808080') as color,
				COALESCE(dr.priority, 1) as priority,
				COALESCE(dr.is_staff, false) as is_staff
			FROM user_discord_roles udr
			JOIN discord_roles dr ON udr.role_id = dr.id
			WHERE udr.user_id = $1::uuid
			ORDER BY COALESCE(dr.priority, 1) DESC
	`

	rows, err := h.DB.Query(rolesQuery, user.ID)
	var discordRoles []map[string]interface{}

	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var role struct {
				ID          string `json:"id"`
				DisplayName string `json:"display_name"`
				Color       string `json:"color"`
				Priority    int    `json:"priority"`
				IsStaff     bool   `json:"is_staff"`
			}

			err := rows.Scan(
				&role.ID, &role.DisplayName, &role.Color, &role.Priority, &role.IsStaff,
			)

			if err != nil {
				continue
			}

			discordRoles = append(discordRoles, map[string]interface{}{
				"id":           role.ID,
				"display_name": role.DisplayName,
				"color":        role.Color,
				"priority":     role.Priority,
				"is_staff":     role.IsStaff,
			})
		}
	}

	// Se não encontrou roles, mas o usuário é staff, usar os dados da query principal
	if len(discordRoles) == 0 && user.IsStaffMember && user.HighestRole != "Member" {
		discordRoles = append(discordRoles, map[string]interface{}{
			"id":           "temp_" + user.ID,
			"display_name": user.HighestRole,
			"color":        user.RoleColor,
			"priority":     user.RolePriority,
			"is_staff":     user.IsStaffMember,
			"description":  user.HighestRole + " Role",
		})
	}

	// ============ BUSCAR SEGUIDORES RECENTES ============
	followersQuery := `
        SELECT u.id::text, u.username, u.avatar_url, f.created_at
        FROM followers f
        JOIN users u ON f.follower_id = u.id
        WHERE f.following_id = $1::uuid
        ORDER BY f.created_at DESC
        LIMIT 5
    `

	followerRows, err := h.DB.Query(followersQuery, user.ID)
	var recentFollowers []map[string]interface{}

	if err == nil {
		defer followerRows.Close()
		for followerRows.Next() {
			var follower struct {
				ID        string    `json:"id"`
				Username  string    `json:"username"`
				AvatarURL string    `json:"avatar_url"`
				CreatedAt time.Time `json:"created_at"`
			}

			err := followerRows.Scan(&follower.ID, &follower.Username, &follower.AvatarURL, &follower.CreatedAt)
			if err != nil {
				continue
			}

			recentFollowers = append(recentFollowers, map[string]interface{}{
				"id":         follower.ID,
				"username":   follower.Username,
				"avatar_url": follower.AvatarURL,
				"followed":   follower.CreatedAt.Format("2006-01-02"),
			})
		}
	}

	// ============ CÁLCULOS BÁSICOS ============
	isOnline := time.Since(user.LastSeen) <= 5*time.Minute
	daysAsMember := int(time.Since(user.JoinDate).Hours() / 24)

	// Avatar final (se não tiver, criar com base na role color)
	avatarURL := user.AvatarURL
	if avatarURL == "" {
		colorHex := strings.TrimPrefix(user.RoleColor, "#")
		if colorHex == "" || colorHex == "808080" {
			colorHex = "0ea5e9"
		}
		avatarURL = fmt.Sprintf("https://ui-avatars.com/api/?name=%s&size=400&background=%s&color=fff&bold=true",
			url.QueryEscape(user.Username),
			colorHex,
		)
	}

	// ============ RESPOSTA FINAL ============
	response := map[string]interface{}{
		"success": true,
		"data": map[string]interface{}{
			"id":               user.ID,
			"username":         user.Username,
			"avatar_url":       avatarURL,
			"discord_id":       user.DiscordID,
			"discord_username": user.DiscordUsername,
			"discord_avatar":   user.DiscordAvatar,
			"samp_name":        user.SAMPName,
			"samp_faction":     user.SAMPFaction,
			"samp_rank":        user.SAMPRank,
			"total_posts":      user.TotalPosts,
			"total_likes":      user.TotalLikes,
			"total_followers":  user.TotalFollowers,
			"total_following":  user.TotalFollowing,
			"join_date":        user.JoinDate.Format("2006-01-02"),
			"last_seen":        user.LastSeen.Format("2006-01-02 15:04:05"),
			"is_online":        isOnline,
			"is_banned":        user.IsBanned,
			"ban_reason":       user.BanReason,
			"banned_until":     nil,
			"highest_role":     user.HighestRole,
			"role_color":       user.RoleColor,
			"role_priority":    user.RolePriority,
			"is_staff_member":  user.IsStaffMember,
			"days_as_member":   daysAsMember,
			"discord_roles":    discordRoles,
			"recent_followers": recentFollowers,
			"created_at":       user.CreatedAt.Format(time.RFC3339),
			"updated_at":       user.UpdatedAt.Format(time.RFC3339),
		},
	}

	if user.BannedUntil != nil {
		response["data"].(map[string]interface{})["banned_until"] = user.BannedUntil.Format(time.RFC3339)
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(response)
}

// ListUsers - Versão FINAL que busca a HIGHEST ROLE de cada usuário
func (h *UserHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	limit, _ := strconv.Atoi(query.Get("limit"))
	faction := query.Get("faction")
	search := query.Get("search")
	sort := query.Get("sort")

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	offset := (page - 1) * limit

	// Query PRINCIPAL - pega usuários
	baseQuery := `
        SELECT 
            u.id::text, 
            u.username, 
            COALESCE(u.avatar_url, '') as avatar_url,
            COALESCE(u.discord_avatar, '') as discord_avatar,
            COALESCE(u.samp_name, '') as samp_name,
            COALESCE(u.samp_faction, '') as samp_faction,
            COALESCE(u.samp_rank, '') as samp_rank,
            u.total_posts,
            u.total_likes,
            u.total_followers,
            u.join_date,
            u.last_seen,
            u.is_staff_member
        FROM users u
        WHERE 1=1
    `

	params := []interface{}{}
	paramCount := 1

	if faction != "" {
		baseQuery += fmt.Sprintf(" AND u.samp_faction ILIKE $%d", paramCount)
		params = append(params, "%"+faction+"%")
		paramCount++
	}

	if search != "" {
		baseQuery += fmt.Sprintf(" AND (u.username ILIKE $%d OR u.samp_name ILIKE $%d)", paramCount, paramCount)
		params = append(params, "%"+search+"%")
		paramCount++
	}

	// Sorting
	orderBy := "u.last_seen DESC"
	switch sort {
	case "posts":
		orderBy = "u.total_posts DESC"
	case "followers":
		orderBy = "u.total_followers DESC"
	case "recent":
		orderBy = "u.last_seen DESC"
	case "staff":
		orderBy = "u.is_staff_member DESC, u.last_seen DESC"
	}

	// Query final
	userQuery := fmt.Sprintf(`
        %s
        ORDER BY %s
        LIMIT $%d OFFSET $%d
    `, baseQuery, orderBy, paramCount, paramCount+1)

	params = append(params, limit, offset)

	rows, err := h.DB.Query(userQuery, params...)
	if err != nil {
		log.Printf("Error fetching users: %v", err)
		http.Error(w, `{"success": false, "error": "Database error"}`, http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var users []map[string]interface{}
	for rows.Next() {
		var user struct {
			ID             string    `json:"id"`
			Username       string    `json:"username"`
			AvatarURL      string    `json:"avatar_url"`
			DiscordAvatar  string    `json:"discord_avatar"`
			SAMPName       string    `json:"samp_name"`
			SAMPFaction    string    `json:"samp_faction"`
			SAMPRank       string    `json:"samp_rank"`
			TotalPosts     int       `json:"total_posts"`
			TotalLikes     int       `json:"total_likes"`
			TotalFollowers int       `json:"total_followers"`
			JoinDate       time.Time `json:"join_date"`
			LastSeen       time.Time `json:"last_seen"`
			IsStaffMember  bool      `json:"is_staff_member"`
		}

		err := rows.Scan(
			&user.ID, &user.Username, &user.AvatarURL, &user.DiscordAvatar,
			&user.SAMPName, &user.SAMPFaction, &user.SAMPRank,
			&user.TotalPosts, &user.TotalLikes, &user.TotalFollowers,
			&user.JoinDate, &user.LastSeen, &user.IsStaffMember,
		)

		if err != nil {
			log.Printf("Error scanning user row: %v", err)
			continue
		}

		// ============== AGORA BUSCA A HIGHEST ROLE ==============
		// Query para buscar a MAIS ALTA ROLE do usuário (staff OU não-staff)
		roleQuery := `
            SELECT dr.display_name, dr.color, dr.priority, dr.is_staff
            FROM user_discord_roles udr
            JOIN discord_roles dr ON udr.role_id = dr.id
            WHERE udr.user_id = $1::uuid
            ORDER BY dr.priority DESC
            LIMIT 1
        `

		var highestRole string = "Member"
		var roleColor string = "#808080"
		var rolePriority int = 1
		var roleIsStaff bool = false

		// Executa a query de role
		err = h.DB.QueryRow(roleQuery, user.ID).Scan(
			&highestRole, &roleColor, &rolePriority, &roleIsStaff,
		)

		// Se não encontrar role ou erro, usar valores padrão
		if err != nil {
			highestRole = "Member"
			roleColor = "#808080"
			rolePriority = 1
			roleIsStaff = false
		}

		// Atualizar is_staff_member se a role for staff
		if roleIsStaff {
			user.IsStaffMember = true
		}

		// ============== FIM DA BUSCA DE ROLE ==============

		// Determinar se está online
		isOnline := time.Since(user.LastSeen) <= 5*time.Minute

		// Avatar inteligente
		avatarURL := user.AvatarURL
		if avatarURL == "" && user.DiscordAvatar != "" {
			// Tentar construir avatar do Discord
			discordQuery := `SELECT discord_id FROM users WHERE id = $1::uuid`
			var discordID string
			if h.DB.QueryRow(discordQuery, user.ID).Scan(&discordID) == nil && discordID != "" {
				avatarURL = fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.png", discordID, user.DiscordAvatar)
			}
		}
		if avatarURL == "" {
			// Usar UI Avatars com base na cor da role
			colorHex := strings.TrimPrefix(roleColor, "#")
			if colorHex == "" || colorHex == "808080" {
				colorHex = "0ea5e9" // Cor padrão do Washington Gaming
			}
			avatarURL = fmt.Sprintf("https://ui-avatars.com/api/?name=%s&size=200&background=%s&color=fff",
				url.QueryEscape(user.Username),
				colorHex,
			)
		}

		users = append(users, map[string]interface{}{
			"id":              user.ID,
			"username":        user.Username,
			"avatar_url":      avatarURL,
			"samp_name":       user.SAMPName,
			"samp_faction":    user.SAMPFaction,
			"samp_rank":       user.SAMPRank,
			"total_posts":     user.TotalPosts,
			"total_likes":     user.TotalLikes,
			"total_followers": user.TotalFollowers,
			"join_date":       user.JoinDate.Format("2006-01-02"),
			"last_seen":       user.LastSeen.Format("2006-01-02 15:04:05"),
			"is_online":       isOnline,
			"highest_role":    highestRole,
			"role_color":      roleColor,
			"role_priority":   rolePriority,
			"is_staff_member": user.IsStaffMember || roleIsStaff,
		})
	}

	// Count total
	countQuery := "SELECT COUNT(*) FROM users"
	var total int
	err = h.DB.QueryRow(countQuery).Scan(&total)
	if err != nil {
		total = len(users)
	}

	response := map[string]interface{}{
		"success": true,
		"count":   len(users),
		"total":   total,
		"page":    page,
		"limit":   limit,
		"pages":   (total + limit - 1) / limit,
		"users":   users,
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(response)
}

// ============================
// FOLLOW SYSTEM
// ============================

// FollowUser - Follow another user
func (h *UserHandler) FollowUser(w http.ResponseWriter, r *http.Request) {
	followerID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	followingID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid user ID", http.StatusBadRequest)
		return
	}

	// Validations
	if followerID == followingID {
		respondError(w, "Cannot follow yourself", http.StatusBadRequest)
		return
	}

	// Check if target user exists and not banned
	var targetBanned bool
	err = h.DB.QueryRow("SELECT is_banned FROM users WHERE id = $1", followingID).Scan(&targetBanned)
	if err == sql.ErrNoRows {
		respondError(w, "User not found", http.StatusNotFound)
		return
	}
	if targetBanned {
		respondError(w, "Cannot follow banned user", http.StatusForbidden)
		return
	}

	// Check if already following
	var exists bool
	h.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM followers WHERE follower_id = $1 AND following_id = $2)",
		followerID, followingID).Scan(&exists)

	if exists {
		respondError(w, "Already following this user", http.StatusConflict)
		return
	}

	// Transaction
	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Error starting transaction", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Insert follow
	_, err = tx.Exec("INSERT INTO followers (follower_id, following_id) VALUES ($1, $2)",
		followerID, followingID)
	if err != nil {
		respondError(w, "Error following user", http.StatusInternalServerError)
		return
	}

	// Update counts
	_, err = tx.Exec("UPDATE users SET total_following = total_following + 1 WHERE id = $1", followerID)
	if err != nil {
		respondError(w, "Error updating follower count", http.StatusInternalServerError)
		return
	}

	_, err = tx.Exec("UPDATE users SET total_followers = total_followers + 1 WHERE id = $1", followingID)
	if err != nil {
		respondError(w, "Error updating following count", http.StatusInternalServerError)
		return
	}

	// Create notification (simplified for now)
	_, err = tx.Exec(`
        INSERT INTO notifications (user_id, type, title, message, related_id, related_type)
        VALUES ($1, 'follow', 'New Follower', $2 || ' started following you', $3, 'user')
    `, followingID, r.Context().Value("username").(string), followerID)
	notifications.CreateNotification(h.DB, followingID, "follow", "New Follower",
		cleanUsername("Check by your self")+" started following you", &followerID, "user")
	if err := tx.Commit(); err != nil {
		respondError(w, "Error committing transaction", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "User followed successfully",
		"data": map[string]string{
			"follower_id":  followerID.String(),
			"following_id": followingID.String(),
		},
	})

}

// UnfollowUser - Unfollow user
func (h *UserHandler) UnfollowUser(w http.ResponseWriter, r *http.Request) {
	followerID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	followingID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid user ID", http.StatusBadRequest)
		return
	}

	// Transaction
	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Error starting transaction", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Delete follow
	result, err := tx.Exec("DELETE FROM followers WHERE follower_id = $1 AND following_id = $2",
		followerID, followingID)
	if err != nil {
		respondError(w, "Error unfollowing user", http.StatusInternalServerError)
		return
	}

	rows, _ := result.RowsAffected()
	if rows == 0 {
		respondError(w, "Not following this user", http.StatusNotFound)
		return
	}

	// Update counts
	_, err = tx.Exec("UPDATE users SET total_following = total_following - 1 WHERE id = $1", followerID)
	if err != nil {
		respondError(w, "Error updating follower count", http.StatusInternalServerError)
		return
	}

	_, err = tx.Exec("UPDATE users SET total_followers = total_followers - 1 WHERE id = $1", followingID)
	if err != nil {
		respondError(w, "Error updating following count", http.StatusInternalServerError)
		return
	}

	if err := tx.Commit(); err != nil {
		respondError(w, "Error committing transaction", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "User unfollowed successfully",
	})
}

// GetFollowers - Get user's followers
// GetFollowers - Get user's followers (VERSÃO QUE FUNCIONA!)
// GetFollowers - Get user's followers (VERSÃO QUE FUNCIONA!)
func (h *UserHandler) GetFollowers(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	userID := vars["id"]

	query := `
					SELECT 
				u.id::text, 
				u.username,
				COALESCE(u.avatar_url, '') as avatar_url,
				COALESCE(u.samp_name, '') as samp_name,
				COALESCE(u.samp_faction, '') as samp_faction,
				u.total_posts,
				u.total_followers,
				f.created_at,
				COALESCE(highest_role.display_name, 'Member') as highest_role,
				COALESCE(highest_role.color, '#808080') as role_color
			FROM followers f
			JOIN users u ON f.follower_id = u.id
			LEFT JOIN LATERAL (
				SELECT dr.display_name, dr.color
				FROM user_discord_roles udr
				JOIN discord_roles dr ON udr.role_id = dr.id
				WHERE udr.user_id = u.id 
					AND dr.is_staff = true
				ORDER BY dr.priority DESC  -- Assumindo que roles têm um campo priority
				LIMIT 1
			) highest_role ON true
			WHERE f.following_id = $1::uuid 
				AND u.is_banned = false
			ORDER BY f.created_at DESC
				LIMIT 50
	`

	rows, err := h.DB.Query(query, userID)
	if err != nil {
		fmt.Printf("❌ Erro GetFollowers: %v\n", err)
		respondError(w, "Error fetching followers", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var followers []map[string]interface{}
	for rows.Next() {
		var follower struct {
			ID             string    `json:"id"`
			Username       string    `json:"username"`
			AvatarURL      string    `json:"avatar_url"`
			SAMPName       string    `json:"samp_name"`
			SAMPFaction    string    `json:"samp_faction"`
			TotalPosts     int       `json:"total_posts"`
			TotalFollowers int       `json:"total_followers"`
			FollowedAt     time.Time `json:"followed_at"`
			HighestRole    string    `json:"highest_role"`
			RoleColor      string    `json:"role_color"`
		}

		err := rows.Scan(
			&follower.ID, &follower.Username, &follower.AvatarURL,
			&follower.SAMPName, &follower.SAMPFaction,
			&follower.TotalPosts, &follower.TotalFollowers, &follower.FollowedAt,
			&follower.HighestRole, &follower.RoleColor,
		)
		if err != nil {
			fmt.Printf("❌ Erro scan follower: %v\n", err)
			continue
		}

		// Avatar final
		avatarURL := follower.AvatarURL
		if avatarURL == "" {
			colorHex := strings.TrimPrefix(follower.RoleColor, "#")
			if colorHex == "" {
				colorHex = "0ea5e9"
			}
			avatarURL = fmt.Sprintf("https://ui-avatars.com/api/?name=%s&size=400&background=%s&color=fff",
				url.QueryEscape(follower.Username),
				colorHex,
			)
		}

		// Online status (se viu nos últimos 5 min)
		isOnline := time.Since(follower.FollowedAt) <= 5*time.Minute

		followers = append(followers, map[string]interface{}{
			"id":              follower.ID,
			"username":        follower.Username,
			"avatar_url":      avatarURL,
			"samp_name":       follower.SAMPName,
			"samp_faction":    follower.SAMPFaction,
			"total_posts":     follower.TotalPosts,
			"total_followers": follower.TotalFollowers,
			"followed_at":     follower.FollowedAt.Format("2006-01-02 15:04:05"),
			"followed_ago":    helpers.TimeSince(follower.FollowedAt),
			"is_online":       isOnline,
			"highest_role":    follower.HighestRole,
			"role_color":      follower.RoleColor,
			"profile_url":     "/api/v1/users/" + follower.ID,
		})
	}

	// Contar total
	var total int
	h.DB.QueryRow("SELECT COUNT(*) FROM followers WHERE following_id = $1::uuid", userID).
		Scan(&total)

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success":   true,
		"count":     len(followers),
		"total":     total,
		"followers": followers,
	})
}

// GetFollowing - Get users followed by user
func (h *UserHandler) GetFollowing(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	userID := vars["id"]

	query := `
		SELECT
			u.id::text,
			u.username,
			COALESCE(u.avatar_url, '') as avatar_url,
			COALESCE(u.samp_name, '') as samp_name,
			COALESCE(u.samp_faction, '') as samp_faction,
			u.total_posts,
			u.total_followers,
			u.last_seen,
			f.created_at,
			COALESCE(highest_role.display_name, 'Member') as highest_role,
			COALESCE(highest_role.color, '#808080') as role_color
		FROM followers f
		JOIN users u ON f.following_id = u.id
		LEFT JOIN LATERAL (
			SELECT dr.display_name, dr.color
			FROM user_discord_roles udr
			JOIN discord_roles dr ON udr.role_id = dr.id
			WHERE udr.user_id = u.id
				AND dr.is_staff = true
			ORDER BY dr.priority DESC
			LIMIT 1
		) highest_role ON true
		WHERE f.follower_id = $1::uuid
			AND u.is_banned = false
		ORDER BY f.created_at DESC
		LIMIT 50
	`

	rows, err := h.DB.Query(query, userID)
	if err != nil {
		fmt.Printf("❌ Erro GetFollowing: %v\n", err)
		respondError(w, "Error fetching following", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var following []map[string]any
	for rows.Next() {
		var row struct {
			ID             string
			Username       string
			AvatarURL      string
			SAMPName       string
			SAMPFaction    string
			TotalPosts     int
			TotalFollowers int
			LastSeen       time.Time
			FollowedAt     time.Time
			HighestRole    string
			RoleColor      string
		}

		err := rows.Scan(
			&row.ID, &row.Username, &row.AvatarURL,
			&row.SAMPName, &row.SAMPFaction,
			&row.TotalPosts, &row.TotalFollowers,
			&row.LastSeen, &row.FollowedAt,
			&row.HighestRole, &row.RoleColor,
		)
		if err != nil {
			fmt.Printf("❌ Erro scan following: %v\n", err)
			continue
		}

		// Avatar fallback igual followers
		avatarURL := row.AvatarURL
		if avatarURL == "" {
			colorHex := strings.TrimPrefix(row.RoleColor, "#")
			if colorHex == "" {
				colorHex = "0ea5e9"
			}
			avatarURL = fmt.Sprintf(
				"https://ui-avatars.com/api/?name=%s&size=400&background=%s&color=fff",
				url.QueryEscape(row.Username),
				colorHex,
			)
		}

		// ✅ Online de verdade: last_seen
		isOnline := time.Since(row.LastSeen) <= 5*time.Minute

		following = append(following, map[string]any{
			"id":              row.ID,
			"username":        row.Username,
			"avatar_url":      avatarURL,
			"samp_name":       row.SAMPName,
			"samp_faction":    row.SAMPFaction,
			"total_posts":     row.TotalPosts,
			"total_followers": row.TotalFollowers,
			"last_seen":       row.LastSeen.Format("2006-01-02 15:04:05"),
			"followed_at":     row.FollowedAt.Format("2006-01-02 15:04:05"),
			"followed_ago":    helpers.TimeSince(row.FollowedAt),
			"is_online":       isOnline,
			"highest_role":    row.HighestRole,
			"role_color":      row.RoleColor,
			"profile_url":     "/api/v1/users/" + row.ID,
		})
	}

	// total de following (para o número bater)
	var total int
	h.DB.QueryRow("SELECT COUNT(*) FROM followers WHERE follower_id = $1::uuid", userID).Scan(&total)

	respondJSON(w, http.StatusOK, map[string]any{
		"success":   true,
		"count":     len(following),
		"total":     total,
		"following": following,
	})
}

// ============================
// USER MANAGEMENT
// ============================

// UpdateProfile - Update authenticated user's profile
func (h *UserHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	var updateData map[string]any
	if err := json.NewDecoder(r.Body).Decode(&updateData); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Build dynamic update query
	query := "UPDATE users SET "
	params := []any{}
	paramCount := 1

	allowedFields := map[string]string{
		"avatar_url":       "avatar_url",
		"samp_name":        "samp_name",
		"samp_faction":     "samp_faction",
		"samp_rank":        "samp_rank",
		"discord_id":       "discord_id",
		"discord_username": "discord_username",
		"discord_avatar":   "discord_avatar",
	}

	for jsonField, dbField := range allowedFields {
		if value, ok := updateData[jsonField]; ok {
			query += dbField + " = $" + strconv.Itoa(paramCount) + ", "
			params = append(params, value)
			paramCount++
		}
	}

	if len(params) == 0 {
		respondError(w, "No valid fields to update", http.StatusBadRequest)
		return
	}

	query = query[:len(query)-2] // Remove trailing comma
	query += ", updated_at = NOW() WHERE id = $" + strconv.Itoa(paramCount)
	params = append(params, userID)

	result, err := h.DB.Exec(query, params...)
	if err != nil {
		respondError(w, "Error updating profile: "+err.Error(), http.StatusInternalServerError)
		return
	}

	rows, _ := result.RowsAffected()
	if rows == 0 {
		respondError(w, "User not found", http.StatusNotFound)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"message":        "Profile updated successfully",
		"updated_fields": len(params) - 1,
	})
}

// ChangePassword - Change user password
func (h *UserHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	var data struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}

	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if len(data.NewPassword) < 6 {
		respondError(w, "New password must be at least 6 characters", http.StatusBadRequest)
		return
	}

	// Get current password hash
	var currentHash string
	err := h.DB.QueryRow("SELECT password_hash FROM users WHERE id = $1", userID).Scan(&currentHash)
	if err != nil {
		respondError(w, "User not found", http.StatusNotFound)
		return
	}

	// Verify current password
	if err := bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(data.CurrentPassword)); err != nil {
		respondError(w, "Current password is incorrect", http.StatusUnauthorized)
		return
	}

	// Hash new password
	newHash, err := bcrypt.GenerateFromPassword([]byte(data.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		respondError(w, "Error processing password", http.StatusInternalServerError)
		return
	}

	// Update password
	_, err = h.DB.Exec("UPDATE users SET password_hash = $1, updated_at = NOW() WHERE id = $2",
		string(newHash), userID)
	if err != nil {
		respondError(w, "Error updating password", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "Password changed successfully",
	})
}

// GetUserStats - Get user statistics
func (h *UserHandler) GetUserStats(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	userID := vars["id"]

	var stats struct {
		TotalPosts     int     `json:"total_posts"`
		TotalThreads   int     `json:"total_threads"`
		TotalLikes     int     `json:"total_likes"`
		TotalFollowers int     `json:"total_followers"`
		TotalFollowing int     `json:"total_following"`
		JoinDays       int     `json:"join_days"`
		AvgPostsPerDay float64 `json:"avg_posts_per_day"`
	}

	// Get basic stats
	err := h.DB.QueryRow(`
        SELECT total_posts, total_likes, total_followers, total_following, 
               EXTRACT(DAY FROM NOW() - join_date) as join_days
        FROM users WHERE id = $1::uuid
    `, userID).Scan(
		&stats.TotalPosts, &stats.TotalLikes, &stats.TotalFollowers, &stats.TotalFollowing, &stats.JoinDays,
	)

	if err == sql.ErrNoRows {
		respondError(w, "User not found", http.StatusNotFound)
		return
	}

	// Get thread count
	h.DB.QueryRow("SELECT COUNT(*) FROM threads WHERE author_id = $1::uuid", userID).Scan(&stats.TotalThreads)

	// Calculate average posts per day
	if stats.JoinDays > 0 {
		stats.AvgPostsPerDay = float64(stats.TotalPosts) / float64(stats.JoinDays)
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"stats":   stats,
	})
}

// SearchUsers - Search users by username or SA-MP name
func (h *UserHandler) SearchUsers(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	if query == "" || len(query) < 2 {
		respondError(w, "Search query must be at least 2 characters", http.StatusBadRequest)
		return
	}

	searchQuery := `
        SELECT id, username, avatar_url, samp_name, samp_faction, total_posts, total_followers, last_seen
        FROM users 
        WHERE (username ILIKE $1 OR samp_name ILIKE $1) 
          AND is_banned = false
        ORDER BY 
          CASE 
            WHEN username ILIKE $1 THEN 1
            WHEN samp_name ILIKE $1 THEN 2
          END,
          total_followers DESC
        LIMIT 20
    `

	rows, err := h.DB.Query(searchQuery, "%"+query+"%")
	if err != nil {
		respondError(w, "Error searching users", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var users []map[string]any
	for rows.Next() {
		var user struct {
			ID             uuid.UUID `json:"id"`
			Username       string    `json:"username"`
			AvatarURL      string    `json:"avatar_url"`
			SAMPName       string    `json:"samp_name"`
			SAMPFaction    string    `json:"samp_faction"`
			TotalPosts     int       `json:"total_posts"`
			TotalFollowers int       `json:"total_followers"`
			LastSeen       time.Time `json:"last_seen"`
		}

		err := rows.Scan(
			&user.ID, &user.Username, &user.AvatarURL,
			&user.SAMPName, &user.SAMPFaction,
			&user.TotalPosts, &user.TotalFollowers, &user.LastSeen,
		)
		if err != nil {
			continue
		}

		users = append(users, map[string]any{
			"id":              user.ID.String(),
			"username":        user.Username,
			"avatar_url":      user.AvatarURL,
			"samp_name":       user.SAMPName,
			"samp_faction":    user.SAMPFaction,
			"total_posts":     user.TotalPosts,
			"total_followers": user.TotalFollowers,
			"is_online":       time.Since(user.LastSeen) < 5*time.Minute,
			"match_score":     calculateMatchScore(user.Username, user.SAMPName, query),
			"profile_url":     "/api/v1/users/" + user.ID.String(),
		})
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"query":   query,
		"count":   len(users),
		"users":   users,
	})
}

// Helper function for match scoring
func calculateMatchScore(username, sampName, query string) int {
	score := 0
	query = strings.ToLower(query)
	usernameLower := strings.ToLower(username)
	sampNameLower := strings.ToLower(sampName)

	if usernameLower == query {
		score += 100
	} else if strings.HasPrefix(usernameLower, query) {
		score += 50
	} else if strings.Contains(usernameLower, query) {
		score += 25
	}

	if sampNameLower == query {
		score += 80
	} else if strings.HasPrefix(sampNameLower, query) {
		score += 40
	} else if strings.Contains(sampNameLower, query) {
		score += 20
	}

	return score
}

// GetUserThreads - Get threads created by user
func (h *UserHandler) GetUserThreads(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	userID := vars["id"]

	query := `
        SELECT t.id, t.title, t.slug, t.content, t.view_count, t.reply_count, t.like_count,
               t.created_at, t.is_pinned, c.name as category_name, c.slug as category_slug
        FROM threads t
        JOIN categories c ON t.category_id = c.id
        WHERE t.author_id = $1::uuid AND t.is_hidden = false
        ORDER BY t.is_pinned DESC, t.created_at DESC
        LIMIT 50
    `

	rows, err := h.DB.Query(query, userID)
	if err != nil {
		respondError(w, "Error fetching user threads", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var threads []map[string]any
	for rows.Next() {
		var thread struct {
			ID           uuid.UUID `json:"id"`
			Title        string    `json:"title"`
			Slug         string    `json:"slug"`
			Content      string    `json:"content"`
			ViewCount    int       `json:"view_count"`
			ReplyCount   int       `json:"reply_count"`
			LikeCount    int       `json:"like_count"`
			CreatedAt    time.Time `json:"created_at"`
			IsPinned     bool      `json:"is_pinned"`
			CategoryName string    `json:"category_name"`
			CategorySlug string    `json:"category_slug"`
		}

		err := rows.Scan(
			&thread.ID, &thread.Title, &thread.Slug, &thread.Content,
			&thread.ViewCount, &thread.ReplyCount, &thread.LikeCount,
			&thread.CreatedAt, &thread.IsPinned,
			&thread.CategoryName, &thread.CategorySlug,
		)
		if err != nil {
			continue
		}

		// Truncate content for listing
		contentPreview := thread.Content
		if len(contentPreview) > 150 {
			contentPreview = contentPreview[:150] + "..."
		}

		threads = append(threads, map[string]any{
			"id":            thread.ID.String(),
			"title":         thread.Title,
			"slug":          thread.Slug,
			"content":       contentPreview,
			"view_count":    thread.ViewCount,
			"reply_count":   thread.ReplyCount,
			"like_count":    thread.LikeCount,
			"created_at":    thread.CreatedAt.Format("2006-01-02 15:04:05"),
			"is_pinned":     thread.IsPinned,
			"category":      thread.CategoryName,
			"category_slug": thread.CategorySlug,
			"url":           fmt.Sprintf("/api/v1/forum/threads/%s", thread.Slug),
			"category_url":  fmt.Sprintf("/api/v1/forum/categories/%s", thread.CategorySlug),
		})
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"count":   len(threads),
		"threads": threads,
	})
}

// GetUserRoles - Get Discord roles of a user
func (h *UserHandler) GetUserRoles(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	userID := vars["id"]

	query := `
			SELECT 
				dr.id,
				COALESCE(dr.name, '') as name,
				COALESCE(dr.display_name, dr.name, '') as display_name,
				COALESCE(dr.color, '#808080') as color,
				COALESCE(dr.priority, 1) as priority,
				COALESCE(dr.is_staff, false) as is_staff,
				COALESCE(dr.is_hidden, false) as is_hidden,
				udr.assigned_at
			FROM user_discord_roles udr
			JOIN discord_roles dr ON udr.role_id = dr.id
			WHERE udr.user_id = $1::uuid
			ORDER BY COALESCE(dr.priority, 1) DESC
	`

	rows, err := h.DB.Query(query, userID)
	if err != nil {
		respondError(w, "Error fetching user roles", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var roles []map[string]any
	for rows.Next() {
		var role struct {
			ID          uuid.UUID `json:"id"`
			Name        string    `json:"name"`
			DisplayName string    `json:"display_name"`
			Color       string    `json:"color"`
			Priority    int       `json:"priority"`
			IsStaff     bool      `json:"is_staff"`
			IsHidden    bool      `json:"is_hidden"`
			AssignedAt  time.Time `json:"assigned_at"`
		}

		err := rows.Scan(
			&role.ID, &role.Name, &role.DisplayName, &role.Color,
			&role.Priority, &role.IsStaff, &role.IsHidden, &role.AssignedAt,
		)
		if err != nil {
			continue
		}

		roles = append(roles, map[string]any{
			"id":            role.ID.String(),
			"name":          role.Name,
			"display_name":  role.DisplayName,
			"color":         role.Color,
			"priority":      role.Priority,
			"is_staff":      role.IsStaff,
			"is_hidden":     role.IsHidden,
			"assigned_at":   role.AssignedAt.Format("2006-01-02"),
			"assigned_days": int(time.Since(role.AssignedAt).Hours() / 24),
		})
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"count":   len(roles),
		"roles":   roles,
	})
}

// Helper function para processar avatar
func getAvatarURL(avatarURL, discordAvatar, username, roleColor string) string {
	if avatarURL != "" {
		return avatarURL
	}

	if discordAvatar != "" && username != "" {
		// Formatar URL do Discord
		return fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.png", username, discordAvatar)
	}

	// Gerar avatar baseado nas iniciais
	colorHex := strings.TrimPrefix(roleColor, "#")
	if colorHex == "" {
		colorHex = "808080"
	}

	return fmt.Sprintf("https://ui-avatars.com/api/?name=%s&size=400&background=%s&color=fff&bold=true&length=2",
		url.QueryEscape(username), colorHex)
}

// GetStaffMembers - Get all staff members (VERSÃO QUE FUNCIONA!)
func (h *UserHandler) GetStaffMembers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	// Query QUE FUNCIONA - baseada no SQL que você testou
	query := `
        SELECT DISTINCT 
            u.id::text,
            u.username,
            u.avatar_url,
            u.discord_avatar,
            u.samp_name,
            u.samp_faction,
            u.samp_rank,
            u.total_posts,
            u.total_likes,
            u.total_followers,
            u.join_date,
            u.last_seen,
            dr.display_name,
            dr.color,
            dr.priority
        FROM users u
        JOIN user_discord_roles udr ON u.id = udr.user_id
        JOIN discord_roles dr ON udr.role_id = dr.id
        WHERE dr.is_staff = true 
          AND u.is_banned = false
        ORDER BY dr.priority DESC, u.username
    `

	rows, err := h.DB.Query(query)
	if err != nil {
		respondError(w, "Error fetching staff: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var staff []map[string]interface{}
	for rows.Next() {
		var (
			id, username, avatarURL, discordAvatar, sampName, sampFaction, sampRank string
			totalPosts, totalLikes, totalFollowers                                  int
			joinDate, lastSeen                                                      time.Time
			displayName, color                                                      string
			priority                                                                int
		)

		err := rows.Scan(
			&id, &username, &avatarURL, &discordAvatar,
			&sampName, &sampFaction, &sampRank,
			&totalPosts, &totalLikes, &totalFollowers,
			&joinDate, &lastSeen,
			&displayName, &color, &priority,
		)
		if err != nil {
			continue
		}

		// Calcular online status
		isOnline := time.Since(lastSeen) < 5*time.Minute

		// Avatar
		finalAvatarURL := avatarURL
		if finalAvatarURL == "" && discordAvatar != "" {
			finalAvatarURL = fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.png", id, discordAvatar)
		}
		if finalAvatarURL == "" {
			colorHex := strings.TrimPrefix(color, "#")
			if colorHex == "" {
				colorHex = "FF0000"
			}
			finalAvatarURL = fmt.Sprintf(
				"https://ui-avatars.com/api/?name=%s&size=400&background=%s&color=fff&bold=true",
				url.QueryEscape(username),
				colorHex,
			)
		}

		staff = append(staff, map[string]interface{}{
			"id":              id,
			"username":        username,
			"avatar_url":      finalAvatarURL,
			"samp_name":       sampName,
			"samp_faction":    sampFaction,
			"samp_rank":       sampRank,
			"total_posts":     totalPosts,
			"total_likes":     totalLikes,
			"total_followers": totalFollowers,
			"join_date":       joinDate.Format("2006-01-02"),
			"last_seen":       lastSeen.Format("2006-01-02 15:04:05"),
			"is_online":       isOnline,
			"highest_role":    displayName,
			"role_color":      color,
			"role_priority":   priority,
			"is_staff_member": true,
			"profile_url":     "/api/v1/users/" + id,
		})
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"count":   len(staff),
		"staff":   staff,
	})
}
