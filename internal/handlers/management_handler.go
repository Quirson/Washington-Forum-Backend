package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"
)

type ManagementHandler struct {
	DB *sql.DB
}

func (h *ManagementHandler) respondJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (h *ManagementHandler) respondError(w http.ResponseWriter, status int, msg string) {
	h.respondJSON(w, status, map[string]any{"success": false, "error": msg})
}

// ============================
// GET /management/users?search=&limit=&offset=&staffOnly=1
// ============================
func (h *ManagementHandler) ListUsersForManagement(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("search"))
	limit := 50
	offset := 0

	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}

	staffOnly := r.URL.Query().Get("staffOnly") == "1"

	var where []string
	var args []any
	argN := 1

	if q != "" {
		where = append(where, "(u.username ILIKE '%' || $"+strconv.Itoa(argN)+" || '%' OR u.email ILIKE '%' || $"+strconv.Itoa(argN)+" || '%' OR u.samp_name ILIKE '%' || $"+strconv.Itoa(argN)+" || '%')")
		args = append(args, q)
		argN++
	}
	if staffOnly {
		where = append(where, "u.is_staff_member = true")
	}

	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}

	rows, err := h.DB.Query(`
		SELECT
			u.id::text,
			u.username,
			u.email,
			COALESCE(u.avatar_url, '') as avatar_url,
			COALESCE(u.samp_name, '') as samp_name,
			COALESCE(u.last_ip::text, '') as last_ip,
			COALESCE(u.is_banned, false) as is_banned,
			COALESCE(u.ban_reason, '') as ban_reason,
			u.banned_until,
			COALESCE(u.is_staff_member, false) as is_staff_member,
			u.join_date,
			u.last_seen,
			COALESCE(dr.name, '') as highest_role,
			COALESCE(dr.priority, 0) as role_priority,
			COALESCE(dr.color, '#FF0000') as role_color
		FROM users u
		LEFT JOIN LATERAL (
			SELECT dr2.name, dr2.priority, dr2.color
			FROM user_discord_roles udr2
			JOIN discord_roles dr2 ON dr2.id = udr2.role_id
			WHERE udr2.user_id = u.id
			ORDER BY COALESCE(dr2.priority, 0) DESC
			LIMIT 1
		) dr ON true
		`+whereSQL+`
		ORDER BY u.created_at DESC
		LIMIT `+strconv.Itoa(limit)+` OFFSET `+strconv.Itoa(offset)+`
	`, args...)

	if err != nil {
		h.respondError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	var users []map[string]any
	for rows.Next() {
		var (
			id, username, email, avatarURL, sampName, lastIP, banReason, highestRole, roleColor string
			isBanned, isStaffMember                                                             bool
			rolePriority                                                                        int
			joinDate, lastSeen                                                                  time.Time
			bannedUntil                                                                         sql.NullTime
		)

		if err := rows.Scan(&id, &username, &email, &avatarURL, &sampName, &lastIP, &isBanned, &banReason, &bannedUntil, &isStaffMember, &joinDate, &lastSeen, &highestRole, &rolePriority, &roleColor); err != nil {
			continue
		}

		var bannedUntilStr any = nil
		if bannedUntil.Valid {
			bannedUntilStr = bannedUntil.Time.Format(time.RFC3339)
		}

		users = append(users, map[string]any{
			"id":              id,
			"username":        username,
			"email":           email,
			"avatar_url":      avatarURL,
			"samp_name":       sampName,
			"last_ip":         lastIP,
			"is_banned":       isBanned,
			"ban_reason":      banReason,
			"banned_until":    bannedUntilStr,
			"is_staff_member": isStaffMember,
			"join_date":       joinDate.Format("2006-01-02"),
			"last_seen":       lastSeen.Format("2006-01-02 15:04:05"),
			"highest_role":    highestRole,
			"role_priority":   rolePriority,
			"role_color":      roleColor,
		})
	}

	h.respondJSON(w, 200, map[string]any{"success": true, "count": len(users), "users": users})
}

// ============================
// PATCH /management/users/{id}/ban
// body: { "reason": "...", "days": 7 }  days opcional (0 = permanente)
// ============================
func (h *ManagementHandler) BanUser(w http.ResponseWriter, r *http.Request) {
	targetID := mux.Vars(r)["id"]

	actorVal := r.Context().Value("user_id")
	if actorVal == nil {
		h.respondError(w, 401, "Unauthorized")
		return
	}
	actorID := actorVal.(uuid.UUID)

	ok, reason := h.canModerateTarget(actorID, targetID)
	if !ok {
		h.respondError(w, 403, reason)
		return
	}

	var body struct {
		Reason string `json:"reason"`
		Days   int    `json:"days"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	reason = strings.TrimSpace(body.Reason)
	if reason == "" {
		reason = "Banned by staff"
	}

	var bannedUntil any = nil
	if body.Days > 0 {
		bannedUntil = time.Now().Add(time.Duration(body.Days) * 24 * time.Hour)
	}

	_, err := h.DB.Exec(`
		UPDATE users
		SET is_banned = true,
		    ban_reason = $2,
		    banned_until = $3,
		    updated_at = now()
		WHERE id = $1
	`, targetID, reason, bannedUntil)

	if err != nil {
		h.respondError(w, 500, err.Error())
		return
	}

	h.respondJSON(w, 200, map[string]any{"success": true, "message": "User banned"})
}

// ============================
// PATCH /management/users/{id}/unban
// ============================
func (h *ManagementHandler) UnbanUser(w http.ResponseWriter, r *http.Request) {
	targetID := mux.Vars(r)["id"]

	_, err := h.DB.Exec(`
		UPDATE users
		SET is_banned = false,
		    ban_reason = NULL,
		    banned_until = NULL,
		    updated_at = now()
		WHERE id = $1
	`, targetID)

	if err != nil {
		h.respondError(w, 500, err.Error())
		return
	}

	h.respondJSON(w, 200, map[string]any{"success": true, "message": "User unbanned"})
}

// ============================
// PUT /management/users/{id}/roles
// body: { "role_ids": ["uuid", "uuid"] }
// -> substitui todas as roles do user (transação)
// ============================
func (h *ManagementHandler) SetUserRoles(w http.ResponseWriter, r *http.Request) {
	targetID := mux.Vars(r)["id"]

	var body struct {
		RoleIDs []string `json:"role_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.respondError(w, 400, "Invalid body")
		return
	}

	actorIDVal := r.Context().Value("user_id")
	if actorIDVal == nil {
		h.respondError(w, 401, "Unauthorized")
		return
	}
	actorUUID := actorIDVal.(uuid.UUID)
	actorID := actorUUID.String()

	tx, err := h.DB.Begin()
	if err != nil {
		h.respondError(w, 500, err.Error())
		return
	}
	defer tx.Rollback()

	// remove antigas
	if _, err := tx.Exec(`DELETE FROM user_discord_roles WHERE user_id = $1`, targetID); err != nil {
		h.respondError(w, 500, err.Error())
		return
	}

	// adiciona novas
	for _, rid := range body.RoleIDs {
		rid = strings.TrimSpace(rid)
		if rid == "" {
			continue
		}
		if _, err := tx.Exec(`
			INSERT INTO user_discord_roles (user_id, role_id, assigned_by)
			VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING
		`, targetID, rid, actorID); err != nil {
			h.respondError(w, 500, err.Error())
			return
		}
	}

	// recalcula is_staff_member (se tiver role staff)
	if _, err := tx.Exec(`
		UPDATE users u
		SET is_staff_member = EXISTS (
			SELECT 1
			FROM user_discord_roles udr
			JOIN discord_roles dr ON dr.id = udr.role_id
			WHERE udr.user_id = u.id AND dr.is_staff = true
		),
		updated_at = now()
		WHERE u.id = $1
	`, targetID); err != nil {
		h.respondError(w, 500, err.Error())
		return
	}

	if err := tx.Commit(); err != nil {
		h.respondError(w, 500, err.Error())
		return
	}

	h.respondJSON(w, 200, map[string]any{"success": true, "message": "Roles updated"})
}

// ============================
// DELETE /management/users/{id}
// -> delete real (cuidado!). Recomendo usar ban/soft-delete.
// ============================
func (h *ManagementHandler) DeleteUser(w http.ResponseWriter, r *http.Request) {
	targetID := mux.Vars(r)["id"]
	actorVal := r.Context().Value("user_id")
	if actorVal == nil {
		h.respondError(w, 401, "Unauthorized")
		return
	}
	actorID := actorVal.(uuid.UUID)

	ok, reason := h.canModerateTarget(actorID, targetID)
	if !ok {
		h.respondError(w, 403, reason)
		return
	}

	// delete real: pode apagar muita coisa por cascata.
	_, err := h.DB.Exec(`DELETE FROM users WHERE id = $1`, targetID)
	if err != nil {
		h.respondError(w, 500, err.Error())
		return
	}
	h.respondJSON(w, 200, map[string]any{"success": true, "message": "User deleted"})
}

// PATCH /management/users/{id}/roles
// PATCH /management/users/{id}/roles
// body: { "add": ["roleUUID"], "remove": ["roleUUID"] }
// PATCH /management/users/{id}/roles
// body: { "add": ["roleUUID"], "remove": ["roleUUID"] }
func (h *ManagementHandler) PatchUserRoles(w http.ResponseWriter, r *http.Request) {
	targetID := mux.Vars(r)["id"]

	var body struct {
		Add    []string `json:"add"`
		Remove []string `json:"remove"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.respondError(w, 400, "Invalid body")
		return
	}

	actorVal := r.Context().Value("user_id")
	if actorVal == nil {
		h.respondError(w, 401, "Unauthorized")
		return
	}
	actorID := actorVal.(uuid.UUID)

	// =========================
	// Helpers
	// =========================
	type RoleInfo struct {
		ID       uuid.UUID
		Name     string
		Priority int
	}

	// limpa strings e parse pra uuid
	parseList := func(list []string) ([]uuid.UUID, []string, bool) {
		outUUID := make([]uuid.UUID, 0, len(list))
		outStr := make([]string, 0, len(list))
		for _, s := range list {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			id, e := uuid.Parse(s)
			if e != nil {
				return nil, nil, false
			}
			outUUID = append(outUUID, id)
			outStr = append(outStr, s)
		}
		return outUUID, outStr, true
	}

	addIDs, addStr, ok := parseList(body.Add)
	if !ok {
		h.respondError(w, 400, "Invalid add role id")
		return
	}
	remIDs, remStr, ok := parseList(body.Remove)
	if !ok {
		h.respondError(w, 400, "Invalid remove role id")
		return
	}

	allRoleIDsStr := make([]string, 0, len(addStr)+len(remStr))
	allRoleIDsStr = append(allRoleIDsStr, addStr...)
	allRoleIDsStr = append(allRoleIDsStr, remStr...)

	// =========================
	// 1) Highest role do ACTOR
	// =========================
	var actorHighest RoleInfo
	err := h.DB.QueryRow(`
		SELECT dr.id, dr.name, COALESCE(dr.priority,0)
		FROM user_discord_roles udr
		JOIN discord_roles dr ON dr.id = udr.role_id
		WHERE udr.user_id = $1
		ORDER BY COALESCE(dr.priority,0) DESC
		LIMIT 1
	`, actorID).Scan(&actorHighest.ID, &actorHighest.Name, &actorHighest.Priority)

	if err != nil {
		h.respondError(w, 403, "No roles / Forbidden")
		return
	}

	isFounder := actorHighest.Priority >= 1000 || strings.EqualFold(actorHighest.Name, "Founder")

	// =========================
	// 2) Carregar RoleInfo das roles pedidas (ADD/REMOVE)
	// ✅ Fix: pq.Array + ::uuid[]
	// =========================
	roles := map[uuid.UUID]RoleInfo{}

	if len(allRoleIDsStr) > 0 {
		rows, err := h.DB.Query(`
			SELECT id, name, COALESCE(priority,0)
			FROM discord_roles
			WHERE id = ANY($1::uuid[])
		`, pq.Array(allRoleIDsStr))
		if err != nil {
			h.respondError(w, 500, err.Error())
			return
		}
		defer rows.Close()

		for rows.Next() {
			var ri RoleInfo
			if err := rows.Scan(&ri.ID, &ri.Name, &ri.Priority); err == nil {
				roles[ri.ID] = ri
			}
		}
	}

	// garante que todas existem mesmo
	for _, rid := range addIDs {
		if _, ok := roles[rid]; !ok {
			h.respondError(w, 400, "Unknown role in add")
			return
		}
	}
	for _, rid := range remIDs {
		if _, ok := roles[rid]; !ok {
			h.respondError(w, 400, "Unknown role in remove")
			return
		}
	}

	// =========================
	// 3) Validação de hierarquia
	// =========================
	canTouchRole := func(ri RoleInfo) bool {
		// Founder pode tudo
		if isFounder {
			return true
		}
		// Ninguém abaixo de Founder pode mexer em Founder
		if ri.Priority >= 1000 || strings.EqualFold(ri.Name, "Founder") {
			return false
		}
		// Só pode mexer em roles ABAIXO dele
		return ri.Priority < actorHighest.Priority
	}

	for _, rid := range addIDs {
		ri := roles[rid]
		if !canTouchRole(ri) {
			h.respondError(w, 403, "You cannot assign this role")
			return
		}
	}
	for _, rid := range remIDs {
		ri := roles[rid]
		if !canTouchRole(ri) {
			h.respondError(w, 403, "You cannot remove this role")
			return
		}
	}

	// =========================
	// 4) Executar em transação
	// =========================
	tx, err := h.DB.Begin()
	if err != nil {
		h.respondError(w, 500, err.Error())
		return
	}
	defer tx.Rollback()

	// REMOVE
	for _, rid := range remIDs {
		if _, err := tx.Exec(`
			DELETE FROM user_discord_roles
			WHERE user_id = $1 AND role_id = $2
		`, targetID, rid); err != nil {
			h.respondError(w, 500, err.Error())
			return
		}
	}

	// ADD
	for _, rid := range addIDs {
		if _, err := tx.Exec(`
			INSERT INTO user_discord_roles (user_id, role_id, assigned_by)
			VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING
		`, targetID, rid, actorID); err != nil {
			h.respondError(w, 500, err.Error())
			return
		}
	}

	// Atualiza is_staff_member baseado em roles staff
	if _, err := tx.Exec(`
		UPDATE users u
		SET is_staff_member = EXISTS (
			SELECT 1
			FROM user_discord_roles udr
			JOIN discord_roles dr ON dr.id = udr.role_id
			WHERE udr.user_id = u.id AND dr.is_staff = true
		),
		updated_at = now()
		WHERE u.id = $1
	`, targetID); err != nil {
		h.respondError(w, 500, err.Error())
		return
	}

	if err := tx.Commit(); err != nil {
		h.respondError(w, 500, err.Error())
		return
	}

	h.respondJSON(w, 200, map[string]any{
		"success": true,
		"message": "Roles updated (patch)",
	})
}
func (h *ManagementHandler) GetUserRoles(w http.ResponseWriter, r *http.Request) {
	targetID := mux.Vars(r)["id"]

	rows, err := h.DB.Query(`
		SELECT 
			dr.id,
			dr.name,
			dr.display_name,
			COALESCE(dr.priority,0),
			COALESCE(dr.color,'#FFFFFF'),
			COALESCE(dr.is_staff,false)
		FROM user_discord_roles udr
		JOIN discord_roles dr ON dr.id = udr.role_id
		WHERE udr.user_id = $1
		ORDER BY dr.priority DESC
	`, targetID)

	if err != nil {
		h.respondError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	var roles []map[string]any
	var highest any = nil

	for rows.Next() {
		var id, name, display, color string
		var priority int
		var isStaff bool

		if err := rows.Scan(&id, &name, &display, &priority, &color, &isStaff); err != nil {
			continue
		}

		role := map[string]any{
			"id":       id,
			"name":     name,
			"display":  display,
			"priority": priority,
			"color":    color,
			"is_staff": isStaff,
		}

		if highest == nil {
			highest = role
		}

		roles = append(roles, role)
	}

	h.respondJSON(w, 200, map[string]any{
		"success": true,
		"roles":   roles,
		"highest": highest,
	})
}
func (h *ManagementHandler) GetAllRoles(w http.ResponseWriter, r *http.Request) {

	rows, err := h.DB.Query(`
		SELECT id, name, display_name, priority, color, is_staff
		FROM discord_roles
		WHERE is_hidden = false
		ORDER BY priority DESC
	`)

	if err != nil {
		h.respondError(w, 500, err.Error())
		return
	}
	defer rows.Close()

	var roles []map[string]any

	for rows.Next() {
		var id, name, display, color string
		var priority int
		var isStaff bool

		rows.Scan(&id, &name, &display, &priority, &color, &isStaff)

		roles = append(roles, map[string]any{
			"id":       id,
			"name":     name,
			"display":  display,
			"priority": priority,
			"color":    color,
			"is_staff": isStaff,
		})
	}

	h.respondJSON(w, 200, map[string]any{
		"success": true,
		"roles":   roles,
	})
}

type RoleInfo struct {
	Name     string
	Priority int
}

func (h *ManagementHandler) getHighestRolePriority(userID string) (RoleInfo, error) {
	var ri RoleInfo
	err := h.DB.QueryRow(`
		SELECT COALESCE(dr.name, ''), COALESCE(dr.priority, 0)
		FROM users u
		LEFT JOIN user_discord_roles udr ON u.id = udr.user_id
		LEFT JOIN discord_roles dr ON dr.id = udr.role_id
		WHERE u.id = $1
		ORDER BY COALESCE(dr.priority,0) DESC
		LIMIT 1
	`, userID).Scan(&ri.Name, &ri.Priority)
	return ri, err
}

func isFounderRole(ri RoleInfo) bool {
	return ri.Priority >= 1000 || strings.EqualFold(ri.Name, "Founder")
}

func (h *ManagementHandler) canModerateTarget(actor uuid.UUID, targetID string) (bool, string) {
	// opcional: bloquear self actions
	if actor.String() == targetID {
		return false, "You cannot moderate yourself"
	}

	actorRole, err := h.getHighestRolePriority(actor.String())
	if err != nil {
		return false, "Forbidden"
	}

	targetRole, err := h.getHighestRolePriority(targetID)
	if err != nil {
		return false, "Target user not found"
	}

	// Founder pode tudo
	if isFounderRole(actorRole) {
		return true, ""
	}

	// ninguém abaixo de Founder mexe em Founder
	if isFounderRole(targetRole) {
		return false, "You cannot moderate a Founder"
	}

	// precisa ser maior que o alvo
	if actorRole.Priority <= targetRole.Priority {
		return false, "You cannot moderate someone with equal or higher rank"
	}

	return true, ""
}
