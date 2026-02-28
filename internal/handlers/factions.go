package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"context"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type FactionListItem struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Tag              *string   `json:"tag"`
	Type             *string   `json:"type"`
	Description      *string   `json:"description"`
	Color            *string   `json:"color"`
	DiscordRoleID    *string   `json:"discord_role_id"`
	DiscordChannelID *string   `json:"discord_channel_id"`
	IsHidden         bool      `json:"is_hidden"`
	MaxMembers       *int      `json:"max_members"`
	LeaderUserID     *string   `json:"leader_user_id"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	MembersCount     int       `json:"members_count"`
	CanView          bool      `json:"can_view"`
	CanChat          bool      `json:"can_chat"`
	CanManageMembers bool      `json:"can_manage_members"`
	CanSetLeader     bool      `json:"can_set_leader"`
	CanEditRanks     bool      `json:"can_edit_ranks"`
	LogoURL          *string   `json:"logo_url"`
}

// =====================================================
// DISCORD ROLE IDS (SOURCE OF TRUTH)
// NEVER USE DISPLAY_NAME FOR PERMISSIONS
// =====================================================

var AllAccessRoleIDs = map[string]bool{
	"1220894568200015982": true, // Founder
	"1430281799518519464": true, // Server Manager
	"1251577139254530089": true, // Management Team
	"1221242416309207040": true, // Head of Staff
	"1283254739009667193": true, // Assistant Head of Staff
	"1430226732870537256": true, // Supervisor
	"1437406964207325295": true, // Ticket Manager
	"1437406998550282343": true, // Faction Organizer
	"1222029744258945104": true, // Senior Administrator

}

const HumanResourcesRoleID = "1464270867562233907" // <- put the real one

// =====================================================
// HANDLER
// =====================================================

type FactionHandler struct {
	DB *sql.DB
}

func NewFactionHandler(db *sql.DB) *FactionHandler {
	return &FactionHandler{DB: db}
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// =====================================================
// FETCH USER DISCORD ROLE IDS
// =====================================================

func (h *FactionHandler) getUserDiscordRoleIDs(userID uuid.UUID) (map[string]bool, error) {
	rows, err := h.DB.Query(`
		SELECT dr.discord_role_id
		FROM user_discord_roles udr
		JOIN discord_roles dr ON dr.id = udr.role_id
		WHERE udr.user_id = $1
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	roles := make(map[string]bool)

	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			roles[id] = true
		}
	}

	return roles, nil
}

func hasAnyRoleID(userRoles map[string]bool, required map[string]bool) bool {
	for r := range required {
		if userRoles[r] {
			return true
		}
	}
	return false
}

func isLegalFactionType(t string) bool {
	switch t {
	case "government", "legal", "department":
		return true
	default:
		return false
	}
}

// =====================================================
// PERMISSIONS STRUCT
// =====================================================

type FactionPerms struct {
	CanView          bool `json:"can_view"`
	CanChat          bool `json:"can_chat"`
	CanManageMembers bool `json:"can_manage_members"`
	CanSetLeader     bool `json:"can_set_leader"`
	CanEditRanks     bool `json:"can_edit_ranks"`
	CanReviewApps    bool `json:"can_review_applications"`
	CanCreateThreads bool `json:"can_create_threads"`
	CanViewThreads   bool `json:"can_view_threads"`
}

// =====================================================
// CORE PERMISSION ENGINE (USED BY MIDDLEWARE + HANDLERS)
// =====================================================

func (h *FactionHandler) computeFactionPerms(userID uuid.UUID, roleIDs map[string]bool, factionID uuid.UUID) (FactionPerms, error) {

	var fType string
	var factionDiscordRole sql.NullString
	var hidden bool

	err := h.DB.QueryRow(`
		SELECT type, discord_role_id, is_hidden
		FROM factions
		WHERE id=$1
	`, factionID).Scan(&fType, &factionDiscordRole, &hidden)

	if err != nil {
		return FactionPerms{}, err
	}

	// ================= ALL ACCESS =================

	if hasAnyRoleID(roleIDs, AllAccessRoleIDs) {
		return FactionPerms{true, true, true, true, true, true, true, true}, nil
	}

	// ================= HR =================

	if roleIDs[HumanResourcesRoleID] {
		if isLegalFactionType(fType) {
			return FactionPerms{true, true, true, true, true, true, true, true}, nil
		}
		return FactionPerms{}, nil
	}

	// ================= MEMBER / LEADER =================

	var isMember, isLeader bool

	_ = h.DB.QueryRow(`
		SELECT
		EXISTS(
			SELECT 1 FROM faction_members
			WHERE faction_id=$1
			AND user_id=$2
			AND leave_date IS NULL
		),
		EXISTS(
			SELECT 1 FROM faction_members
			WHERE faction_id=$1
			AND user_id=$2
			AND is_leader=true
			AND leave_date IS NULL
		)
	`, factionID, userID).Scan(&isMember, &isLeader)

	hasFactionRole := false

	if factionDiscordRole.Valid {
		_ = h.DB.QueryRow(`
			SELECT EXISTS(
				SELECT 1
				FROM user_discord_roles udr
				JOIN discord_roles dr ON dr.id = udr.role_id
				WHERE udr.user_id=$1
				AND dr.discord_role_id=$2
			)
		`, userID, factionDiscordRole.String).Scan(&hasFactionRole)
	}

	canView := isMember || isLeader || hasFactionRole

	if hidden && !canView {
		return FactionPerms{}, nil
	}

	canChat := canView

	canSetLeader := isLeader
	canReviewApps := isLeader

	// HR pode review e set leader só em legal/government/department
	if roleIDs[HumanResourcesRoleID] && isLegalFactionType(fType) {
		canSetLeader = true
		canReviewApps = true
	}

	// All access faz tudo
	if hasAnyRoleID(roleIDs, AllAccessRoleIDs) {
		return FactionPerms{true, true, true, true, true, true, true, true}, nil
	}

	return FactionPerms{
		CanView:          canView,
		CanChat:          canChat,
		CanManageMembers: isLeader,
		CanSetLeader:     canSetLeader,
		CanEditRanks:     isLeader,
		CanReviewApps:    canReviewApps,
		CanCreateThreads: isLeader,
		CanViewThreads:   canView,
	}, nil
}

// =====================================================
// 🔥 FACTION PERMISSION MIDDLEWARE
// THIS IS PRODUCTION LEVEL
// =====================================================

func RequireFactionPermission(handler *FactionHandler, permission string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {

		val := r.Context().Value("user_id")
		userID, ok := val.(uuid.UUID)
		if !ok {
			// aqui escolhe: ou retorna 401, ou trata como visitante
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}

		vars := mux.Vars(r)
		factionID, err := uuid.Parse(vars["id"])
		if err != nil {
			respondError(w, "Invalid faction id", http.StatusBadRequest)
			return
		}

		roles, err := handler.getUserDiscordRoleIDs(userID)
		if err != nil {
			respondError(w, "Database error", http.StatusInternalServerError)
			return
		}

		perms, err := handler.computeFactionPerms(userID, roles, factionID)
		if err != nil {
			respondError(w, "Permission check failed", http.StatusInternalServerError)
			return
		}

		allowed := false

		switch permission {
		case "view":
			// ← MUDANÇA AQUI: VIEW é SEMPRE permitido para quem está logado
			allowed = true

		case "manage_members":
			allowed = perms.CanManageMembers || perms.CanSetLeader

		case "set_leader":
			allowed = perms.CanSetLeader

		case "edit_ranks":
			allowed = perms.CanEditRanks

		case "chat":
			allowed = perms.CanChat

		case "review_applications":
			allowed = perms.CanReviewApps
		case "view_threads":
			allowed = perms.CanViewThreads
		case "create_threads":
			allowed = perms.CanCreateThreads
		}

		if !allowed {
			respondError(w, "Not authorized", http.StatusForbidden)
			return
		}

		// inject faction perms into context for handler usage
		ctx := r.Context()
		ctx = context.WithValue(ctx, "faction_perms", perms)

		next.ServeHTTP(w, r.WithContext(ctx))
	}
}

// =====================================================
// GET FACTIONS
// =====================================================

func (h *FactionHandler) GetFactions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	rows, err := h.DB.QueryContext(ctx, `
		SELECT
        	f.id, f.name, f.tag, f.type, f.description, f.color,
        	f.discord_role_id, f.discord_channel_id,
        	f.is_hidden, f.max_members, f.leader_user_id,
        	f.created_at, f.updated_at,
        	COALESCE((
            	SELECT COUNT(*)
            	FROM faction_members fm
            	WHERE fm.faction_id = f.id AND fm.leave_date IS NULL
        	), 0) AS members_count,
        	f.logo_url
    	FROM factions f
    	ORDER BY f.name ASC
	`)
	if err != nil {
		log.Printf("❌ GetFactions query error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "db query failed"})
		return
	}
	defer rows.Close()

	out := make([]FactionListItem, 0)
	for rows.Next() {
		var f FactionListItem
		if err := rows.Scan(
			&f.ID, &f.Name, &f.Tag, &f.Type, &f.Description, &f.Color,
			&f.DiscordRoleID, &f.DiscordChannelID,
			&f.IsHidden, &f.MaxMembers, &f.LeaderUserID,
			&f.CreatedAt, &f.UpdatedAt,
			&f.MembersCount,
			&f.LogoURL,
		); err != nil {
			log.Printf("❌ GetFactions scan error: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "scan failed"})
			return
		}
		out = append(out, f)
	}

	if err := rows.Err(); err != nil {
		log.Printf("❌ GetFactions rows error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "rows error"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"factions": out})
}

func (h *FactionHandler) GetFaction(w http.ResponseWriter, r *http.Request) {
	val := r.Context().Value("user_id")
	userID, ok := val.(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}

	roleIDs, err := h.getUserDiscordRoleIDs(userID)
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	perms, err := h.computeFactionPerms(userID, roleIDs, factionID)
	if err != nil { // ← SÓ CHECA ERRO
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	var f FactionListItem
	err = h.DB.QueryRow(`
    	SELECT
        	f.id, f.name, f.tag, f.type, f.description, f.color,
        	f.discord_role_id, f.discord_channel_id,
        	f.is_hidden, f.max_members, f.leader_user_id,
        	f.created_at, f.updated_at,
        	COALESCE((
            	SELECT COUNT(*)
            	FROM faction_members fm
            	WHERE fm.faction_id = f.id AND fm.leave_date IS NULL
        	), 0) AS members_count,
        	f.logo_url
    	FROM factions f
    	WHERE f.id=$1
		`, factionID).Scan(
		&f.ID, &f.Name, &f.Tag, &f.Type, &f.Description, &f.Color,
		&f.DiscordRoleID, &f.DiscordChannelID,
		&f.IsHidden, &f.MaxMembers, &f.LeaderUserID,
		&f.CreatedAt, &f.UpdatedAt,
		&f.MembersCount,
		&f.LogoURL,
	)

	if err != nil {
		respondError(w, "Faction not found", http.StatusNotFound)
		return
	}

	// members
	rows, err := h.DB.Query(`
		SELECT
			u.id,
			u.username,
			u.avatar_url,
			fm.rank_title,
			fm.rank_level,
			fm.is_leader
		FROM faction_members fm
		JOIN users u ON u.id = fm.user_id
		WHERE fm.faction_id=$1 AND fm.leave_date IS NULL
		ORDER BY fm.is_leader DESC, fm.rank_level DESC, u.username ASC
	`, factionID)
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type Member struct {
		UserID    string  `json:"user_id"`
		Username  string  `json:"username"`
		AvatarURL *string `json:"avatar_url"`
		RankTitle *string `json:"rank_title"`
		RankLevel *int    `json:"rank_level"`
		IsLeader  bool    `json:"is_leader"`
	}

	members := make([]Member, 0)
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.UserID, &m.Username, &m.AvatarURL, &m.RankTitle, &m.RankLevel, &m.IsLeader); err == nil {
			members = append(members, m)
		}
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success":     true,
		"faction":     f,
		"members":     members,
		"permissions": perms,
	})
}
func (h *FactionHandler) getUserRoleNames(userID uuid.UUID) (map[string]bool, error) {
	rows, err := h.DB.Query(`
		SELECT display_name
		FROM user_discord_roles udr
		JOIN discord_roles dr ON dr.id = udr.role_id
		WHERE udr.user_id = $1
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	roles := make(map[string]bool)
	for rows.Next() {
		var name sql.NullString
		if err := rows.Scan(&name); err == nil && name.Valid {
			roles[name.String] = true
		}
	}
	return roles, nil
}
func (h *FactionHandler) AddFactionMember(w http.ResponseWriter, r *http.Request) {
	actorID, ok := r.Context().Value("user_id").(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}

	// ✅ PEGA ROLE IDS (não names)
	roleIDs, err := h.getUserDiscordRoleIDs(actorID)
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	perms, err := h.computeFactionPerms(actorID, roleIDs, factionID)
	if err != nil {
		respondError(w, "Permission check failed", http.StatusInternalServerError)
		return
	}

	if !perms.CanManageMembers && !perms.CanSetLeader {
		respondError(w, "Not authorized", http.StatusForbidden)
		return
	}

	var body struct {
		UserID    string `json:"user_id"`
		RankTitle string `json:"rank_title"`
		RankLevel int    `json:"rank_level"`
	}

	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		respondError(w, "Invalid body", http.StatusBadRequest)
		return
	}

	userUUID, err := uuid.Parse(body.UserID)
	if err != nil {
		respondError(w, "Invalid user_id", http.StatusBadRequest)
		return
	}

	_, err = h.DB.Exec(`
        INSERT INTO faction_members (id, faction_id, user_id, rank_title, rank_level, join_date)
        VALUES (gen_random_uuid(), $1, $2, $3, $4, NOW())
    `, factionID, userUUID, body.RankTitle, body.RankLevel)

	if err != nil {
		respondError(w, "Error adding member", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

func (h *FactionHandler) RemoveFactionMember(w http.ResponseWriter, r *http.Request) {
	actorID, ok := r.Context().Value("user_id").(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}
	userID, err := uuid.Parse(vars["user_id"])
	if err != nil {
		respondError(w, "Invalid user id", http.StatusBadRequest)
		return
	}

	// ✅ ROLE IDS
	roleIDs, err := h.getUserDiscordRoleIDs(actorID)
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	perms, err := h.computeFactionPerms(actorID, roleIDs, factionID)
	if err != nil {
		respondError(w, "Permission check failed", http.StatusInternalServerError)
		return
	}

	if !perms.CanManageMembers && !perms.CanSetLeader {
		respondError(w, "Not authorized", http.StatusForbidden)
		return
	}

	_, err = h.DB.Exec(`
        UPDATE faction_members
    	SET leave_date = NOW()
    	WHERE faction_id=$1 AND user_id=$2 AND leave_date IS NULL
    `, factionID, userID)

	if err != nil {
		respondError(w, "Error removing member", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{"success": true})
}

// =====================================================
// SET LEADER (MIDDLEWARE PROTECTED)
// =====================================================

func (h *FactionHandler) SetFactionLeader(w http.ResponseWriter, r *http.Request) {

	vars := mux.Vars(r)
	factionID, _ := uuid.Parse(vars["id"])

	var body struct {
		UserID string `json:"user_id"`
	}

	json.NewDecoder(r.Body).Decode(&body)
	newLeaderID, _ := uuid.Parse(body.UserID)

	tx, _ := h.DB.Begin()
	defer tx.Rollback()

	// remove old leader
	tx.Exec(`UPDATE faction_members SET is_leader=false WHERE faction_id=$1`, factionID)

	// ensure membership
	tx.Exec(`
	INSERT INTO faction_members (id, faction_id, user_id, rank_title, rank_level, is_leader, join_date)
	SELECT gen_random_uuid(), $1, $2, 'Leader', 100, true, NOW()
	WHERE NOT EXISTS (
		SELECT 1 FROM faction_members WHERE faction_id=$1 AND user_id=$2 AND leave_date IS NULL
	)
	`, factionID, newLeaderID)

	tx.Exec(`
	UPDATE faction_members
	SET is_leader=true, rank_title='Leader', rank_level=100
	WHERE faction_id=$1 AND user_id=$2
	`, factionID, newLeaderID)

	tx.Exec(`UPDATE factions SET leader_user_id=$1 WHERE id=$2`, newLeaderID, factionID)

	tx.Commit()

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
	})
}
func (h *FactionHandler) getOrCreateFactionConversationID(ctx context.Context, factionID uuid.UUID) (uuid.UUID, error) {
	// 1) Se já existe na tabela ponte
	var convID uuid.UUID
	err := h.DB.QueryRowContext(ctx, `
		SELECT conversation_id
		FROM faction_conversations
		WHERE faction_id = $1
	`, factionID).Scan(&convID)

	if err == nil {
		return convID, nil
	}
	if err != sql.ErrNoRows {
		return uuid.Nil, err
	}

	// 2) Criar nova conversation de grupo
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback()

	// buscar nome da facção
	var factionName string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM factions WHERE id=$1`, factionID).Scan(&factionName); err != nil {
		return uuid.Nil, err
	}

	convID = uuid.New()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO conversations (id, is_group, name, created_at, updated_at)
		VALUES ($1, true, $2, NOW(), NOW())
	`, convID, factionName)
	if err != nil {
		return uuid.Nil, err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO faction_conversations (faction_id, conversation_id, created_at)
		VALUES ($1, $2, NOW())
	`, factionID, convID)
	if err != nil {
		return uuid.Nil, err
	}

	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}

	return convID, nil
}
func (h *FactionHandler) GetMyFactionApplication(w http.ResponseWriter, r *http.Request) {
	actorVal := r.Context().Value("user_id")
	actorID, ok := actorVal.(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}

	// buscar application do user
	type App struct {
		ID         string     `json:"id"`
		FactionID  string     `json:"faction_id"`
		UserID     string     `json:"user_id"`
		Status     string     `json:"status"`
		Location   *string    `json:"location"`
		Message    *string    `json:"message"`
		ReviewedBy *string    `json:"reviewed_by"`
		ReviewedAt *time.Time `json:"reviewed_at"`
		ReviewNote *string    `json:"review_note"`
		CreatedAt  time.Time  `json:"created_at"`
		UpdatedAt  time.Time  `json:"updated_at"`
	}

	var a App
	err = h.DB.QueryRow(`
		SELECT id::text, faction_id::text, user_id::text,
		       status, location, message, reviewed_by::text, reviewed_at, review_note,
		       created_at, updated_at
		FROM faction_applications
		WHERE faction_id=$1 AND user_id=$2
	`, factionID, actorID).Scan(
		&a.ID, &a.FactionID, &a.UserID,
		&a.Status, &a.Location, &a.Message, &a.ReviewedBy, &a.ReviewedAt, &a.ReviewNote,
		&a.CreatedAt, &a.UpdatedAt,
	)

	if err == sql.ErrNoRows {
		respondJSON(w, http.StatusOK, map[string]any{
			"success":     true,
			"application": nil,
		})
		return
	}
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success":     true,
		"application": a,
	})
}
func (h *FactionHandler) ListFactionThreads(w http.ResponseWriter, r *http.Request) {
	actorID, ok := r.Context().Value("user_id").(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	_ = actorID // já validou login

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}

	limit := 30
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, _ := strconv.Atoi(v); n > 0 && n <= 100 {
			limit = n
		}
	}

	rows, err := h.DB.Query(`
        SELECT
            t.id::text,
            t.title,
            t.slug,
            t.content,
            COALESCE(t.image_url,'') as image_url,
            t.author_id::text,
            COALESCE(u.username,'Unknown') as author_name,
            COALESCE(u.avatar_url,'') as author_avatar,
            t.is_pinned,
            t.is_locked,
            t.reply_count,
            t.view_count,
            t.last_reply_at,
            t.created_at
        FROM threads t
        LEFT JOIN users u ON u.id = t.author_id
        WHERE t.faction_id = $1
          AND t.is_hidden = false
        ORDER BY t.is_pinned DESC, t.created_at DESC
        LIMIT $2
    `, factionID, limit)
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type Item struct {
		ID           string     `json:"id"`
		Title        string     `json:"title"`
		Slug         string     `json:"slug"`
		Content      string     `json:"content"`
		ImageURL     string     `json:"image_url"`
		AuthorID     *string    `json:"author_id"`
		AuthorName   string     `json:"author_name"`
		AuthorAvatar string     `json:"author_avatar"`
		IsPinned     bool       `json:"is_pinned"`
		IsLocked     bool       `json:"is_locked"`
		ReplyCount   int        `json:"reply_count"`
		ViewCount    int        `json:"view_count"`
		LastReplyAt  *time.Time `json:"last_reply_at"`
		CreatedAt    time.Time  `json:"created_at"`
	}

	out := []Item{}
	for rows.Next() {
		var it Item
		var authorID sql.NullString
		if err := rows.Scan(
			&it.ID, &it.Title, &it.Slug, &it.Content, &it.ImageURL,
			&authorID, &it.AuthorName, &it.AuthorAvatar,
			&it.IsPinned, &it.IsLocked,
			&it.ReplyCount, &it.ViewCount,
			&it.LastReplyAt, &it.CreatedAt,
		); err == nil {
			if authorID.Valid {
				it.AuthorID = &authorID.String
			}
			out = append(out, it)
		}
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"threads": out,
	})
}
func (h *FactionHandler) CreateFactionThread(w http.ResponseWriter, r *http.Request) {
	actorID, ok := r.Context().Value("user_id").(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}

	var body struct {
		Title    string `json:"title"`
		Content  string `json:"content"`
		ImageURL string `json:"image_url"` // vindo do teu /media/upload/base64
		Pinned   bool   `json:"is_pinned"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		respondError(w, "Invalid body", http.StatusBadRequest)
		return
	}

	title := strings.TrimSpace(body.Title)
	content := strings.TrimSpace(body.Content)
	if len(title) < 3 || len(content) < 3 {
		respondError(w, "Title/content too short", http.StatusBadRequest)
		return
	}

	baseSlug := makeSlug(title)
	slug := fmt.Sprintf("f-%s-%s", factionID.String()[:8], baseSlug) // ✅ evita conflito global no threads_slug_key

	// tenta inserir; se der conflito, adiciona sufixo
	id := uuid.New()
	err = h.DB.QueryRow(`
        INSERT INTO threads (id, title, slug, content, author_id, faction_id, is_pinned, image_url, created_at, updated_at)
        VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8,''), NOW(), NOW())
        RETURNING id::text
    `, id, title, slug, content, actorID, factionID, body.Pinned, body.ImageURL).Scan(new(string))

	if err != nil {
		// slug conflit
		slug2 := fmt.Sprintf("%s-%s", slug, uuid.New().String()[:6])
		_, err2 := h.DB.Exec(`
            INSERT INTO threads (id, title, slug, content, author_id, faction_id, is_pinned, image_url, created_at, updated_at)
            VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8,''), NOW(), NOW())
        `, id, title, slug2, content, actorID, factionID, body.Pinned, body.ImageURL)
		if err2 != nil {
			respondError(w, "Database error", http.StatusInternalServerError)
			return
		}
		slug = slug2
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"thread": map[string]any{
			"id":    id.String(),
			"slug":  slug,
			"title": title,
		},
	})
}
func (h *FactionHandler) GetFactionThread(w http.ResponseWriter, r *http.Request) {
	actorID, ok := r.Context().Value("user_id").(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}
	slug := vars["slug"]

	type Thread struct {
		ID        string    `json:"id"`
		Title     string    `json:"title"`
		Slug      string    `json:"slug"`
		Content   string    `json:"content"`
		ImageURL  string    `json:"image_url"`
		IsLocked  bool      `json:"is_locked"`
		CreatedAt time.Time `json:"created_at"`
	}

	var th Thread
	err = h.DB.QueryRow(`
        SELECT id::text, title, slug, content, COALESCE(image_url,''), is_locked, created_at
        FROM threads
        WHERE faction_id=$1 AND slug=$2 AND is_hidden=false
    `, factionID, slug).Scan(&th.ID, &th.Title, &th.Slug, &th.Content, &th.ImageURL, &th.IsLocked, &th.CreatedAt)

	if err == sql.ErrNoRows {
		respondError(w, "Thread not found", http.StatusNotFound)
		return
	}
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	// increment views + registrar view (opcional)
	_, _ = h.DB.Exec(`UPDATE threads SET view_count=view_count+1 WHERE slug=$1 AND faction_id=$2`, slug, factionID)
	_, _ = h.DB.Exec(`
        INSERT INTO thread_views (thread_id, user_id, viewed_at)
        VALUES ($1, $2, NOW())
    `, uuid.MustParse(th.ID), actorID)

	// replies
	rows, err := h.DB.Query(`
        SELECT
            r.id::text,
            r.content,
            r.author_id::text,
            COALESCE(u.username,'Unknown') as author_name,
            COALESCE(u.avatar_url,'') as author_avatar,
            r.created_at
        FROM replies r
        LEFT JOIN users u ON u.id = r.author_id
        WHERE r.thread_id = $1
          AND r.is_hidden=false
          AND r.is_deleted=false
        ORDER BY r.created_at ASC
        LIMIT 300
    `, uuid.MustParse(th.ID))
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type Reply struct {
		ID           string    `json:"id"`
		Content      string    `json:"content"`
		AuthorID     *string   `json:"author_id"`
		AuthorName   string    `json:"author_name"`
		AuthorAvatar string    `json:"author_avatar"`
		CreatedAt    time.Time `json:"created_at"`
	}

	replies := []Reply{}
	for rows.Next() {
		var rp Reply
		var aid sql.NullString
		if err := rows.Scan(&rp.ID, &rp.Content, &aid, &rp.AuthorName, &rp.AuthorAvatar, &rp.CreatedAt); err == nil {
			if aid.Valid {
				rp.AuthorID = &aid.String
			}
			replies = append(replies, rp)
		}
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"thread":  th,
		"replies": replies,
	})
}
func (h *FactionHandler) CreateFactionReply(w http.ResponseWriter, r *http.Request) {
	actorID, ok := r.Context().Value("user_id").(uuid.UUID)
	if !ok {
		respondError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	vars := mux.Vars(r)
	factionID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, "Invalid faction id", http.StatusBadRequest)
		return
	}
	slug := vars["slug"]

	var threadID uuid.UUID
	var locked bool
	err = h.DB.QueryRow(`
        SELECT id, is_locked
        FROM threads
        WHERE faction_id=$1 AND slug=$2 AND is_hidden=false
    `, factionID, slug).Scan(&threadID, &locked)
	if err == sql.ErrNoRows {
		respondError(w, "Thread not found", http.StatusNotFound)
		return
	}
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	if locked {
		respondError(w, "Thread is locked", http.StatusForbidden)
		return
	}

	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		respondError(w, "Invalid body", http.StatusBadRequest)
		return
	}
	content := strings.TrimSpace(body.Content)
	if len(content) < 1 {
		respondError(w, "Empty content", http.StatusBadRequest)
		return
	}

	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	replyID := uuid.New()
	_, err = tx.Exec(`
        INSERT INTO replies (id, thread_id, author_id, content, created_at, updated_at)
        VALUES ($1, $2, $3, $4, NOW(), NOW())
    `, replyID, threadID, actorID, content)
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	_, _ = tx.Exec(`
        UPDATE threads
        SET reply_count = reply_count + 1,
            last_reply_at = NOW(),
            last_reply_by = $1,
            updated_at = NOW()
        WHERE id = $2
    `, actorID, threadID)

	if err := tx.Commit(); err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"reply": map[string]any{
			"id": replyID.String(),
		},
	})
}
func makeSlug(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = regexp.MustCompile(`[^a-z0-9\s-]`).ReplaceAllString(s, "")
	s = regexp.MustCompile(`\s+`).ReplaceAllString(s, "-")
	s = regexp.MustCompile(`-+`).ReplaceAllString(s, "-")
	if s == "" {
		s = uuid.New().String()
	}
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}
