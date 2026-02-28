package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"forum-backend/pkg/auth"
	"forum-backend/pkg/helpers"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
)

type DiscordHandler struct {
	DB          *sql.DB
	OAuthConfig *oauth2.Config
}

// DiscordUser representa dados do usuário do Discord
type DiscordUser struct {
	ID            string `json:"id"`
	Username      string `json:"username"`
	Discriminator string `json:"discriminator"`
	Avatar        string `json:"avatar"`
	Email         string `json:"email"`
	Verified      bool   `json:"verified"`
	GlobalName    string `json:"global_name"`
}

// ConnectDiscord - Iniciar conexão OAuth com Discord
func (h *DiscordHandler) ConnectDiscord(w http.ResponseWriter, r *http.Request) {
	if h.OAuthConfig == nil {
		respondError(w, "Discord OAuth não configurado. Configure DISCORD_CLIENT_ID e DISCORD_CLIENT_SECRET no .env", http.StatusServiceUnavailable)
		return
	}

	// Verificar ação (register ou connect)
	action := r.URL.Query().Get("action")
	if action == "" {
		action = "connect"
	}

	// Estado para segurança
	state := fmt.Sprintf("action=%s", action)

	// Se usuário já está logado, incluir user ID no state
	userID := r.Context().Value("user_id")
	if userID != nil {
		state = fmt.Sprintf("%s&user_id=%s", state, userID.(uuid.UUID).String())
	}

	// URL de autorização
	authURL := h.OAuthConfig.AuthCodeURL(state, oauth2.AccessTypeOffline)

	// Redireciona para Discord
	http.Redirect(w, r, authURL, http.StatusFound)
}

// DiscordCallback - Callback do OAuth
func (h *DiscordHandler) DiscordCallback(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	code := query.Get("code")
	if code == "" {
		respondError(w, "Código de autorização não fornecido", http.StatusBadRequest)
		return
	}

	state := query.Get("state")

	// Parse state
	stateParams := parseState(state)
	action := stateParams["action"]
	if action == "" {
		action = "connect"
	}

	// Trocar código por token
	token, err := h.OAuthConfig.Exchange(r.Context(), code)
	if err != nil {
		respondError(w, "Falha ao obter token do Discord", http.StatusInternalServerError)
		return
	}

	// Obter dados do usuário do Discord
	discordUser, err := h.getDiscordUser(token.AccessToken)
	if err != nil {
		respondError(w, "Falha ao obter dados do Discord", http.StatusInternalServerError)
		return
	}

	// Processar baseado na ação
	switch action {
	case "register":
		h.handleDiscordRegister(w, r, discordUser, token.AccessToken)
	case "connect":
		h.handleDiscordConnect(w, r, discordUser, token.AccessToken, stateParams)
	default:
		respondError(w, "Ação inválida", http.StatusBadRequest)
	}
}

// handleDiscordRegister - Registrar com Discord
func (h *DiscordHandler) handleDiscordRegister(w http.ResponseWriter, r *http.Request,
	discordUser *DiscordUser, accessToken string) {

	// Verificar se Discord já está registrado
	var existingUserID uuid.UUID
	err := h.DB.QueryRow("SELECT id FROM users WHERE discord_id = $1", discordUser.ID).
		Scan(&existingUserID)

	if err == nil {
		// Discord já registrado - redirecionar para login
		frontendURL := getFrontendURL()
		redirectURL := fmt.Sprintf("%s/login?error=discord_already_registered", frontendURL)
		http.Redirect(w, r, redirectURL, http.StatusFound)
		return
	}

	// Verificar se email já existe
	if discordUser.Email != "" {
		err = h.DB.QueryRow("SELECT id FROM users WHERE email = $1", discordUser.Email).
			Scan(&existingUserID)

		if err == nil {
			// Email já existe - oferecer vincular
			frontendURL := getFrontendURL()
			redirectURL := fmt.Sprintf("%s/link-account?user_id=%s&discord_id=%s",
				frontendURL, existingUserID.String(), discordUser.ID)
			http.Redirect(w, r, redirectURL, http.StatusFound)
			return
		}
	}

	// Criar nova conta
	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Erro ao iniciar transação", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Gerar username
	username := discordUser.GlobalName
	if username == "" {
		username = discordUser.Username
	}

	// Limpar e validar username
	username = cleanUsername(username)

	// Verificar se username já existe
	var usernameCount int
	tx.QueryRow("SELECT COUNT(*) FROM users WHERE username = $1", username).Scan(&usernameCount)

	if usernameCount > 0 {
		username = fmt.Sprintf("%s_%s", username, discordUser.ID[:4])
	}

	// Avatar URL
	avatarURL := getDiscordAvatarURL(discordUser.ID, discordUser.Avatar)

	// Gerar senha aleatória (usuário pode mudar depois)
	randomPassword := uuid.New().String()[:12]
	hashedPassword, _ := bcrypt.GenerateFromPassword([]byte(randomPassword), bcrypt.DefaultCost)

	// Criar usuário
	userID := uuid.New()
	_, err = tx.Exec(`
        INSERT INTO users (id, username, email, password_hash, discord_id, 
                          discord_username, discord_avatar, join_date, created_at, updated_at)
        VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW(), NOW())
    `, userID, username, discordUser.Email, string(hashedPassword),
		discordUser.ID, discordUser.Username, avatarURL)

	if err != nil {
		respondError(w, "Erro ao criar usuário: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Sincronizar roles do Discord
	rolesSynced := h.syncDiscordRoles(tx, userID, discordUser.ID, accessToken)

	// Gerar token JWT
	tokenString, err := auth.GenerateToken(userID, username, discordUser.Email, []string{})
	if err != nil {
		respondError(w, "Erro ao gerar token", http.StatusInternalServerError)
		return
	}

	// Registrar no audit log
	tx.Exec(`
        INSERT INTO audit_logs (user_id, action, entity_type, entity_id, new_values)
        VALUES ($1, 'discord_register', 'user', $2, $3)
    `, userID, userID, fmt.Sprintf(`{"discord_id": "%s", "username": "%s", "roles_synced": %d}`,
		discordUser.ID, discordUser.Username, rolesSynced))

	if err := tx.Commit(); err != nil {
		respondError(w, "Erro ao finalizar registro", http.StatusInternalServerError)
		return
	}

	// Redirecionar para frontend com token
	frontendURL := getFrontendURL()
	redirectURL := fmt.Sprintf("%s/auth/callback?token=%s&discord_linked=true&username=%s&action=register",
		frontendURL, tokenString, username)

	http.Redirect(w, r, redirectURL, http.StatusFound)
}

// handleDiscordConnect - Conectar Discord a conta existente
// handleDiscordConnect - Conectar Discord a conta existente
func (h *DiscordHandler) handleDiscordConnect(w http.ResponseWriter, r *http.Request,
	discordUser *DiscordUser, accessToken string, stateParams map[string]string) {

	userIDStr := stateParams["user_id"]
	var userID uuid.UUID

	// Se user_id não está no state, verificar se usuário está logado via contexto
	if userIDStr == "" {
		ctxUserID := r.Context().Value("user_id")
		if ctxUserID == nil {
			// Não está logado - redirecionar para login
			frontendURL := getFrontendURL()
			redirectURL := fmt.Sprintf("%s/login?error=not_logged_in&discord_id=%s",
				frontendURL, discordUser.ID)
			http.Redirect(w, r, redirectURL, http.StatusFound)
			return
		}
		userID = ctxUserID.(uuid.UUID)
	} else {
		var err error
		userID, err = uuid.Parse(userIDStr)
		if err != nil {
			respondError(w, "ID de usuário inválido", http.StatusBadRequest)
			return
		}
	}

	// Verificar se Discord já está conectado a outra conta
	var existingUserID uuid.UUID
	err := h.DB.QueryRow("SELECT id FROM users WHERE discord_id = $1", discordUser.ID).
		Scan(&existingUserID)

	if err == nil && existingUserID != uuid.Nil {
		if existingUserID == userID {
			// Já está conectado a esta conta - atualizar
			h.updateDiscordConnection(w, r, userID, discordUser, accessToken) // SEM "return" aqui!
			return                                                            // APENAS O return
		} else {
			// Conectado a outra conta - conflito
			frontendURL := getFrontendURL()
			redirectURL := fmt.Sprintf("%s/discord-conflict?current_user=%s&existing_user=%s&discord_id=%s",
				frontendURL, userID.String(), existingUserID.String(), discordUser.ID)
			http.Redirect(w, r, redirectURL, http.StatusFound)
			return
		}
	}

	// Conectar Discord à conta
	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Erro ao iniciar transação", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Avatar URL
	avatarURL := getDiscordAvatarURL(discordUser.ID, discordUser.Avatar)

	// Atualizar usuário
	_, err = tx.Exec(`
        UPDATE users 
        SET discord_id = $1, discord_username = $2, discord_avatar = $3,
            updated_at = NOW()
        WHERE id = $4
    `, discordUser.ID, discordUser.Username, avatarURL, userID)

	if err != nil {
		respondError(w, "Erro ao conectar Discord", http.StatusInternalServerError)
		return
	}

	// Sincronizar roles
	rolesSynced := h.syncDiscordRoles(tx, userID, discordUser.ID, accessToken)

	// Registrar ação
	tx.Exec(`
        INSERT INTO audit_logs (user_id, action, entity_type, entity_id, new_values)
        VALUES ($1, 'discord_connect', 'user', $2, $3)
    `, userID, userID, fmt.Sprintf(`{"discord_id": "%s", "username": "%s", "roles_synced": %d}`,
		discordUser.ID, discordUser.Username, rolesSynced))

	if err := tx.Commit(); err != nil {
		respondError(w, "Erro ao finalizar conexão", http.StatusInternalServerError)
		return
	}

	// Redirecionar para sucesso
	frontendURL := getFrontendURL()
	redirectURL := fmt.Sprintf("%s/profile?discord_connected=true&roles_synced=%d",
		frontendURL, rolesSynced)

	http.Redirect(w, r, redirectURL, http.StatusFound)
}

// syncDiscordRoles - Sincronizar roles do Discord
func (h *DiscordHandler) syncDiscordRoles(tx *sql.Tx, userID uuid.UUID,
	discordUserID, accessToken string) int {

	// Obter guild ID do .env
	guildID := os.Getenv("DISCORD_GUILD_ID")
	if guildID == "" {
		return 0 // Não há servidor configurado
	}

	// Obter membro do servidor
	member, err := h.getGuildMember(accessToken, guildID, discordUserID)
	if err != nil {
		// Logar erro mas continuar
		fmt.Printf("Aviso: Não foi possível obter membro do servidor: %v\n", err)
		return 0
	}

	// Limpar roles antigas
	tx.Exec("DELETE FROM user_discord_roles WHERE user_id = $1", userID)

	// Sincronizar novas roles
	rolesSynced := 0
	for _, roleID := range member.Roles {
		var dbRoleID uuid.UUID
		err := tx.QueryRow(`
            SELECT id FROM discord_roles WHERE discord_role_id = $1
        `, roleID).Scan(&dbRoleID)

		if err == nil && dbRoleID != uuid.Nil {
			_, err = tx.Exec(`
                INSERT INTO user_discord_roles (user_id, role_id, assigned_at)
                VALUES ($1, $2, NOW())
                ON CONFLICT (user_id, role_id) DO NOTHING
            `, userID, dbRoleID)

			if err == nil {
				rolesSynced++
			}
		}
	}

	return rolesSynced
}

// GetDiscordStatus - Verificar status da conexão Discord
func (h *DiscordHandler) GetDiscordStatus(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	var discordInfo struct {
		DiscordID  string                   `json:"discord_id"`
		Username   string                   `json:"username"`
		Avatar     string                   `json:"avatar"`
		LastSync   time.Time                `json:"last_sync"`
		RolesCount int                      `json:"roles_count"`
		RolesList  []map[string]interface{} `json:"roles_list"`
	}

	// Obter info básica
	err := h.DB.QueryRow(`
        SELECT u.discord_id, u.discord_username, u.discord_avatar,
               COALESCE(MAX(a.created_at), u.updated_at) as last_sync
        FROM users u
        LEFT JOIN audit_logs a ON u.id = a.user_id AND a.action LIKE 'discord_%'
        WHERE u.id = $1
        GROUP BY u.id, u.discord_id, u.discord_username, u.discord_avatar, u.updated_at
    `, userID).Scan(&discordInfo.DiscordID, &discordInfo.Username,
		&discordInfo.Avatar, &discordInfo.LastSync)

	if err != nil && err != sql.ErrNoRows {
		respondError(w, "Erro ao buscar status do Discord", http.StatusInternalServerError)
		return
	}

	isLinked := discordInfo.DiscordID != ""

	// Obter roles detalhadas
	if isLinked {
		rows, _ := h.DB.Query(`
            SELECT dr.name, dr.display_name, dr.color, dr.priority, dr.is_staff
            FROM user_discord_roles udr
            JOIN discord_roles dr ON udr.role_id = dr.id
            WHERE udr.user_id = $1
            ORDER BY dr.priority DESC
        `, userID)

		for rows.Next() {
			var name, displayName, color string
			var priority int
			var isStaff bool
			rows.Scan(&name, &displayName, &color, &priority, &isStaff)

			discordInfo.RolesList = append(discordInfo.RolesList, map[string]interface{}{
				"name":         name,
				"display_name": displayName,
				"color":        color,
				"priority":     priority,
				"is_staff":     isStaff,
				"icon":         getRoleIcon(name),
			})
		}
		rows.Close()
		discordInfo.RolesCount = len(discordInfo.RolesList)
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"discord": map[string]interface{}{
			"is_linked":     isLinked,
			"id":            discordInfo.DiscordID,
			"username":      discordInfo.Username,
			"avatar":        discordInfo.Avatar,
			"last_sync":     discordInfo.LastSync.Format("2006-01-02 15:04:05"),
			"last_sync_ago": helpers.TimeSince(discordInfo.LastSync),
			"roles_count":   discordInfo.RolesCount,
			"roles":         discordInfo.RolesList,
			"needs_sync":    isLinked && time.Since(discordInfo.LastSync) > 24*time.Hour,
		},
	})
}

// SyncDiscordRoles - Sincronizar manualmente
func (h *DiscordHandler) SyncDiscordRoles(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	// Verificar se Discord está conectado
	var discordID string
	err := h.DB.QueryRow("SELECT discord_id FROM users WHERE id = $1", userID).
		Scan(&discordID)

	if err != nil || discordID == "" {
		respondError(w, "Conta Discord não conectada", http.StatusBadRequest)
		return
	}

	// Aqui você implementaria a sincronização via bot Discord
	// Por enquanto, apenas marca como precisa de sync

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Sincronização solicitada. As roles serão atualizadas em breve pelo bot.",
		"note":    "O bot do Discord atualiza roles automaticamente a cada 24h",
	})
}

// DisconnectDiscord - Desconectar Discord
func (h *DiscordHandler) DisconnectDiscord(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Erro ao iniciar transação", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Obter Discord ID antes de desconectar (para log)
	var discordID string
	tx.QueryRow("SELECT discord_id FROM users WHERE id = $1", userID).Scan(&discordID)

	// Desconectar
	_, err = tx.Exec(`
        UPDATE users 
        SET discord_id = NULL, discord_username = NULL, discord_avatar = NULL,
            updated_at = NOW()
        WHERE id = $1
    `, userID)

	if err != nil {
		respondError(w, "Erro ao desconectar Discord", http.StatusInternalServerError)
		return
	}

	// Limpar roles do Discord
	_, err = tx.Exec("DELETE FROM user_discord_roles WHERE user_id = $1", userID)
	if err != nil {
		respondError(w, "Erro ao limpar roles", http.StatusInternalServerError)
		return
	}

	// Registrar ação
	tx.Exec(`
        INSERT INTO audit_logs (user_id, action, entity_type, entity_id, old_values)
        VALUES ($1, 'discord_disconnect', 'user', $2, $3)
    `, userID, userID, fmt.Sprintf(`{"discord_id": "%s"}`, discordID))

	if err := tx.Commit(); err != nil {
		respondError(w, "Erro ao finalizar desconexão", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Conta Discord desconectada com sucesso",
	})
}

// ===== HELPER FUNCTIONS =====

func (h *DiscordHandler) getDiscordUser(accessToken string) (*DiscordUser, error) {
	req, err := http.NewRequest("GET", "https://discord.com/api/users/@me", nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+accessToken)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	var user DiscordUser
	if err := json.Unmarshal(body, &user); err != nil {
		return nil, err
	}

	return &user, nil
}

func (h *DiscordHandler) getGuildMember(accessToken, guildID, userID string) (*struct {
	User  DiscordUser `json:"user"`
	Roles []string    `json:"roles"`
}, error) {
	// NOTA: Para obter membros do servidor, precisamos de um bot token
	// Esta função requer configuração adicional

	// Por enquanto, retornar estrutura vazia
	return &struct {
		User  DiscordUser `json:"user"`
		Roles []string    `json:"roles"`
	}{
		User:  DiscordUser{ID: userID},
		Roles: []string{},
	}, nil
}

func (h *DiscordHandler) updateDiscordConnection(w http.ResponseWriter, r *http.Request,
	userID uuid.UUID, discordUser *DiscordUser, accessToken string) {

	// Similar ao handleDiscordConnect, mas para atualização
	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Erro ao iniciar transação", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	avatarURL := getDiscordAvatarURL(discordUser.ID, discordUser.Avatar)

	_, err = tx.Exec(`
        UPDATE users 
        SET discord_username = $1, discord_avatar = $2, updated_at = NOW()
        WHERE id = $3 AND discord_id = $4
    `, discordUser.Username, avatarURL, userID, discordUser.ID)

	// Sincronizar roles
	h.syncDiscordRoles(tx, userID, discordUser.ID, accessToken)

	if err := tx.Commit(); err != nil {
		respondError(w, "Erro ao atualizar conexão", http.StatusInternalServerError)
		return
	}

	frontendURL := getFrontendURL()
	redirectURL := fmt.Sprintf("%s/profile?discord_updated=true", frontendURL)
	http.Redirect(w, r, redirectURL, http.StatusFound)
}

// ===== UTILITY FUNCTIONS =====

func parseState(state string) map[string]string {
	params := make(map[string]string)
	if state == "" {
		return params
	}

	parts := strings.Split(state, "&")
	for _, part := range parts {
		kv := strings.Split(part, "=")
		if len(kv) == 2 {
			params[kv[0]] = kv[1]
		}
	}

	return params
}

func cleanUsername(username string) string {
	// Remover caracteres especiais
	username = strings.ToLower(username)
	username = strings.ReplaceAll(username, " ", "_")
	username = strings.ReplaceAll(username, ".", "_")
	username = strings.ReplaceAll(username, "-", "_")

	// Manter apenas alfanuméricos e underscore
	var result strings.Builder
	for _, ch := range username {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' {
			result.WriteRune(ch)
		}
	}

	cleaned := result.String()

	// Limitar tamanho
	if len(cleaned) > 30 {
		cleaned = cleaned[:30]
	}

	return cleaned
}

func getDiscordAvatarURL(userID, avatarHash string) string {
	if avatarHash == "" {
		return ""
	}

	// Determinar extensão baseada no hash
	var ext string
	if strings.HasPrefix(avatarHash, "a_") {
		ext = "gif" // Avatar animado
	} else {
		ext = "png"
	}

	return fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.%s",
		userID, avatarHash, ext)
}

func getFrontendURL() string {
	frontendURL := os.Getenv("FRONTEND_URL")
	if frontendURL == "" {
		frontendURL = "http://localhost:3000"
	}
	return frontendURL
}

func getRoleIcon(roleName string) string {
	icons := map[string]string{
		"Founder":              "👑",
		"Server Manager":       "⚡",
		"Senior Administrator": "⭐",
		"Administrator":        "🛡️",
		"Moderator":            "👮",
		"Helper":               "🆘",
		"Content Creator":      "🎨",
		"VIP":                  "💎",
		"Donator":              "💰",
		"Server Booster":       "🚀",
		"White House":          "🏛️",
		"FBI":                  "🕵️",
		"SAPD":                 "👮‍♂️",
		"SAMD":                 "🚑",
		"Army":                 "🎖️",
		"Grove":                "🟢",
		"Ballas":               "🟣",
		"Vagos":                "🟡",
		"Yakuza":               "🗾",
		"Russian Mafia":        "🇷🇺",
		"Italian Mafia":        "🇮🇹",
		"Veteran Player":       "🎮",
		"Verified":             "✅",
	}

	if icon, ok := icons[roleName]; ok {
		return icon
	}

	// Fallback baseado em palavras-chave
	if strings.Contains(strings.ToLower(roleName), "staff") {
		return "🛡️"
	}
	if strings.Contains(strings.ToLower(roleName), "manager") {
		return "⚡"
	}
	if strings.Contains(strings.ToLower(roleName), "admin") {
		return "⭐"
	}
	if strings.Contains(strings.ToLower(roleName), "mod") {
		return "👮"
	}
	if strings.Contains(strings.ToLower(roleName), "helper") {
		return "🆘"
	}

	return "🔹"
}
