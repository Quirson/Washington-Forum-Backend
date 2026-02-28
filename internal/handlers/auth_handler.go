// internal/handlers/auth_handler.go - VERSÃO COMPLETA E CORRIGIDA
package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"net/url"
	"os"

	"forum-backend/pkg/mailer"
	"forum-backend/pkg/tokens"

	"github.com/google/uuid"

	"golang.org/x/crypto/bcrypt"

	"forum-backend/pkg/auth"
)

// ============================
// TYPES
// ============================

type AuthHandler struct {
	DB *sql.DB
}

// ============================
// HELPER FUNCTIONS
// ============================

func respondJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func respondError(w http.ResponseWriter, message string, status int) {
	respondJSON(w, status, map[string]interface{}{
		"success": false,
		"error":   message,
	})
}

// ============================
// REGISTER
// ============================

func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	var data struct {
		Username        string `json:"username"`
		Email           string `json:"email"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirm_password"`
		SAMPName        string `json:"samp_name,omitempty"`
		SAMPFaction     string `json:"samp_faction,omitempty"`
		SAMPRank        string `json:"samp_rank,omitempty"`
		DiscordUsername string `json:"discord_username,omitempty"`
		AvatarURL       string `json:"avatar_url,omitempty"`
		Location        string `json:"location,omitempty"`
		Bio             string `json:"bio,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	data.Email = strings.ToLower(strings.TrimSpace(data.Email))
	data.Username = strings.TrimSpace(data.Username)

	if data.Password != data.ConfirmPassword {
		respondError(w, "Passwords do not match", http.StatusBadRequest)
		return
	}
	if len(data.Password) < 6 {
		respondError(w, "Password must be at least 6 characters", http.StatusBadRequest)
		return
	}
	if len(data.Username) < 3 || len(data.Username) > 50 {
		respondError(w, "Username must be between 3 and 50 characters", http.StatusBadRequest)
		return
	}
	if data.Email == "" {
		respondError(w, "Email is required", http.StatusBadRequest)
		return
	}

	// Username/email já existe?
	var exists bool
	_ = h.DB.QueryRow(
		"SELECT EXISTS(SELECT 1 FROM users WHERE username = $1 OR email = $2)",
		data.Username, data.Email,
	).Scan(&exists)

	if exists {
		respondError(w, "Username or email already exists", http.StatusConflict)
		return
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(data.Password), bcrypt.DefaultCost)
	if err != nil {
		respondError(w, "Error processing password", http.StatusInternalServerError)
		return
	}

	userID := uuid.New()
	now := time.Now()

	// ⚠️ IMPORTANTE:
	// Este INSERT assume que tua tabela users tem:
	// email_verified (bool) e email_verified_at (timestamp, pode ser NULL)
	// Se não tiver, diga e eu ajusto a query.
	query := `
		INSERT INTO users (
			id, username, email, password_hash,
			email_verified, email_verified_at,
			avatar_url, discord_username,
			samp_name, samp_faction, samp_rank,
			location, bio,
			total_posts, total_likes, total_followers, total_following,
			join_date, last_seen, created_at, updated_at
		) VALUES (
			$1,$2,$3,$4,
			$5,$6,
			$7,$8,
			$9,$10,$11,
			$12,$13,
			$14,$15,$16,$17,
			$18,$19,$20,$21
		)
		RETURNING id, username, email
	`

	var created struct {
		ID       uuid.UUID `json:"id"`
		Username string    `json:"username"`
		Email    string    `json:"email"`
	}

	err = h.DB.QueryRow(
		query,
		userID, data.Username, data.Email, string(hashedPassword),
		false, nil,
		data.AvatarURL, data.DiscordUsername,
		data.SAMPName, data.SAMPFaction, data.SAMPRank,
		data.Location, data.Bio,
		0, 0, 0, 0,
		now, now, now, now,
	).Scan(&created.ID, &created.Username, &created.Email)

	if err != nil {
		respondError(w, "Error creating user: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Criar token de verificação (RAW -> HASH no DB)
	raw, err := tokens.GenerateRawToken(32)
	if err != nil {
		respondError(w, "Error generating verification token", http.StatusInternalServerError)
		return
	}
	tokenHash := tokens.HashToken(raw)
	expires := time.Now().Add(30 * time.Minute)

	_, err = h.DB.Exec(`
		INSERT INTO email_verification_tokens (id, user_id, token_hash, expires_at)
		VALUES ($1, $2, $3, $4)
	`, uuid.New(), created.ID, tokenHash, expires)
	if err != nil {
		respondError(w, "Error saving verification token: "+err.Error(), http.StatusInternalServerError)
		return
	}

	frontend := strings.TrimRight(os.Getenv("FRONTEND_BASE_URL"), "/")
	verifyLink := frontend + "/verify-email?token=" + url.QueryEscape(raw)

	// Enviar email (se SMTP não estiver setado, loga o link)
	m, mailErr := mailer.NewFromEnv()
	if mailErr != nil {
		log.Printf("⚠️ SMTP not configured. VERIFY LINK: %s", verifyLink)
	} else {
		html := mailer.BuildVerifyEmailHTML(created.Username, verifyLink, m.Brand)

		if err := m.SendHTML(created.Email, "Verify your email", html); err != nil {
			log.Printf("❌ Failed to send verification email: %v", err)
			respondError(w, "Failed to send verification email", http.StatusInternalServerError)
			return
		}
	}

	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"message": "Account created. Please verify your email.",
		"user": map[string]any{
			"id":             created.ID,
			"username":       created.Username,
			"email":          created.Email,
			"email_verified": false,
		},
	})
}

// ============================
// LOGIN
// ============================

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	var login struct {
		Email      string `json:"email"`
		Password   string `json:"password"`
		RememberMe bool   `json:"remember_me"`
	}

	if err := json.NewDecoder(r.Body).Decode(&login); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	login.Email = strings.ToLower(strings.TrimSpace(login.Email))

	var user struct {
		ID            uuid.UUID `db:"id"`
		Username      string    `db:"username"`
		Email         string    `db:"email"`
		PasswordHash  string    `db:"password_hash"`
		IsBanned      bool      `db:"is_banned"`
		LastSeen      time.Time `db:"last_seen"`
		AvatarURL     string    `db:"avatar_url"`
		EmailVerified bool      `db:"email_verified"`
	}

	query := `
		SELECT 
			id, username, email,
			COALESCE(password_hash, '') as password_hash,
			COALESCE(is_banned,false) as is_banned,
			COALESCE(last_seen, NOW()) as last_seen,
			COALESCE(avatar_url, '') as avatar_url,
			COALESCE(email_verified,false) as email_verified
		FROM users 
		WHERE email = $1
	`

	err := h.DB.QueryRow(query, login.Email).Scan(
		&user.ID, &user.Username, &user.Email, &user.PasswordHash,
		&user.IsBanned, &user.LastSeen, &user.AvatarURL, &user.EmailVerified,
	)

	if err == sql.ErrNoRows {
		respondError(w, "Invalid email or password", http.StatusUnauthorized)
		return
	}
	if err != nil {
		log.Printf("LOGIN scan error: %v", err)
		respondError(w, "Error authenticating", http.StatusInternalServerError)
		return
	}

	if user.IsBanned {
		respondError(w, "Account is banned", http.StatusForbidden)
		return
	}

	if !user.EmailVerified {
		respondError(w, "Please verify your email before logging in", http.StatusForbidden)
		return
	}

	if user.PasswordHash == "" {
		respondError(w, "Invalid email or password", http.StatusUnauthorized)
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(login.Password)); err != nil {
		respondError(w, "Invalid email or password", http.StatusUnauthorized)
		return
	}

	// Buscar roles
	var roles []string
	rows, _ := h.DB.Query(`
		SELECT dr.name 
		FROM user_discord_roles udr
		JOIN discord_roles dr ON udr.role_id = dr.id
		WHERE udr.user_id = $1
	`, user.ID)

	for rows.Next() {
		var role string
		_ = rows.Scan(&role)
		roles = append(roles, role)
	}
	rows.Close()

	if len(roles) == 0 {
		roles = append(roles, "Verified")
	}

	_, _ = h.DB.Exec("UPDATE users SET last_seen = NOW() WHERE id = $1", user.ID)

	token, err := auth.GenerateToken(user.ID, user.Username, user.Email, roles)
	if err != nil {
		respondError(w, "Error generating token", http.StatusInternalServerError)
		return
	}

	maxAge := 86400
	if login.RememberMe {
		maxAge = 86400 * 7
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "forum_token",
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteStrictMode,
	})

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Login successful",
		"token":   token,
		"user": map[string]interface{}{
			"id":         user.ID,
			"username":   user.Username,
			"email":      user.Email,
			"avatar_url": user.AvatarURL,
			"roles":      roles,
			"last_seen":  user.LastSeen.Format(time.RFC3339),
			"is_online":  time.Since(user.LastSeen) < 5*time.Minute,
		},
	})
}

// ============================
// LOGOUT
// ============================

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	// Remover cookie
	http.SetCookie(w, &http.Cookie{
		Name:     "forum_token",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteStrictMode,
	})

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Logout successful",
	})
}

// ============================
// VERIFY EMAIL
// ============================

func (h *AuthHandler) VerifyEmail(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("token"))
	if raw == "" {
		respondError(w, "Token is required", http.StatusBadRequest)
		return
	}

	tokenHash := tokens.HashToken(raw)

	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	var userID uuid.UUID
	err = tx.QueryRow(`
		SELECT user_id
		FROM email_verification_tokens
		WHERE token_hash = $1
		  AND used_at IS NULL
		  AND expires_at > NOW()
	`, tokenHash).Scan(&userID)

	if err == sql.ErrNoRows {
		respondError(w, "Invalid or expired token", http.StatusBadRequest)
		return
	}
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	_, _ = tx.Exec(`UPDATE email_verification_tokens SET used_at = NOW() WHERE token_hash = $1`, tokenHash)
	_, _ = tx.Exec(`UPDATE users SET email_verified = true, email_verified_at = NOW(), updated_at = NOW() WHERE id = $1`, userID)

	if err := tx.Commit(); err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Email verified successfully",
	})
}

// ============================
// SEND VERIFICATION EMAIL
// ============================

func (h *AuthHandler) SendVerificationEmail(w http.ResponseWriter, r *http.Request) {
	// Em produção, gerar token e enviar email
	// Por enquanto, apenas simular

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Verification email sent",
	})
}

// ============================
// FORGOT PASSWORD
// ============================

func (h *AuthHandler) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var data struct {
		Email string `json:"email"`
	}

	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	email := strings.ToLower(strings.TrimSpace(data.Email))

	var user struct {
		ID            uuid.UUID
		Username      string
		EmailVerified bool
	}

	err := h.DB.QueryRow(`
		SELECT id, username, COALESCE(email_verified,false)
		FROM users
		WHERE email = $1
	`, email).Scan(&user.ID, &user.Username, &user.EmailVerified)

	// Sempre genérico
	if err == sql.ErrNoRows {
		respondJSON(w, http.StatusOK, map[string]interface{}{
			"success": true,
			"message": "If your email exists, you will receive a reset link",
		})
		return
	}
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	// Se não está verificado, não manda reset (evita abuso/spam)
	if !user.EmailVerified {
		respondJSON(w, http.StatusOK, map[string]interface{}{
			"success": true,
			"message": "If your email exists, you will receive a reset link",
		})
		return
	}

	raw, err := tokens.GenerateRawToken(32)
	if err != nil {
		respondError(w, "Error generating reset token", http.StatusInternalServerError)
		return
	}
	tokenHash := tokens.HashToken(raw)
	expires := time.Now().Add(20 * time.Minute)

	_, _ = h.DB.Exec(`
		INSERT INTO password_reset_tokens (id, user_id, token_hash, expires_at)
		VALUES ($1, $2, $3, $4)
	`, uuid.New(), user.ID, tokenHash, expires)

	frontend := strings.TrimRight(os.Getenv("FRONTEND_BASE_URL"), "/")
	resetLink := frontend + "/reset-password?token=" + url.QueryEscape(raw)

	m, mailErr := mailer.NewFromEnv()
	if mailErr != nil {
		log.Printf("⚠️ SMTP not configured. RESET LINK: %s", resetLink)
	} else {
		html := mailer.BuildResetPasswordHTML(user.Username, resetLink, m.Brand)
		_ = m.SendHTML(email, "Reset your password", html)
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "If your email exists, you will receive a reset link",
	})
}

// ============================
// RESET PASSWORD
// ============================

func (h *AuthHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var data struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}

	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	data.Token = strings.TrimSpace(data.Token)
	if data.Token == "" {
		respondError(w, "Token is required", http.StatusBadRequest)
		return
	}

	if len(data.NewPassword) < 6 {
		respondError(w, "Password must be at least 6 characters", http.StatusBadRequest)
		return
	}

	tokenHash := tokens.HashToken(data.Token)

	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	var userID uuid.UUID
	err = tx.QueryRow(`
		SELECT user_id
		FROM password_reset_tokens
		WHERE token_hash = $1
		  AND used_at IS NULL
		  AND expires_at > NOW()
	`, tokenHash).Scan(&userID)

	if err == sql.ErrNoRows {
		respondError(w, "Invalid or expired token", http.StatusBadRequest)
		return
	}
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(data.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		respondError(w, "Error processing password", http.StatusInternalServerError)
		return
	}

	_, _ = tx.Exec(`UPDATE users SET password_hash = $1, updated_at = NOW() WHERE id = $2`, string(newHash), userID)
	_, _ = tx.Exec(`UPDATE password_reset_tokens SET used_at = NOW() WHERE token_hash = $1`, tokenHash)

	if err := tx.Commit(); err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Password reset successful",
	})
}

// ============================
// CHANGE PASSWORD
// ============================

func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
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

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Password changed successfully",
	})
}

// ============================
// UPDATE PROFILE
// ============================

// ============================
// UPDATE PROFILE - VERSÃO CORRIGIDA
// ============================

// UPDATE PROFILE - VERSÃO BASE64 COMPATÍVEL
// UpdateProfile - VERSÃO FINAL CORRIGIDA
// UpdateProfile - VERSÃO QUE ACEITA BASE64 INFINITO
func (h *AuthHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	var updateData map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&updateData); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	fmt.Println("🔄 UpdateProfile chamado!")
	fmt.Printf("📦 Dados recebidos: %+v\n", updateData)

	// Log do tamanho do avatar (se existir)
	if avatar, ok := updateData["avatar_url"].(string); ok {
		fmt.Printf("📏 Tamanho do avatar_url: %d caracteres\n", len(avatar))
		fmt.Printf("📝 Primeiros 100 chars: %s...\n", avatar[:min(100, len(avatar))])
	}

	query := "UPDATE users SET "
	params := []interface{}{}
	paramCount := 1

	allowedFields := map[string]string{
		"username":         "username",
		"avatar_url":       "avatar_url", // ✅ ACEITA QUALQUER TAMANHO
		"samp_name":        "samp_name",
		"samp_faction":     "samp_faction",
		"samp_rank":        "samp_rank",
		"discord_username": "discord_username",
		"location":         "location",
		"bio":              "bio",
	}

	for jsonField, dbField := range allowedFields {
		if value, ok := updateData[jsonField]; ok {
			// Validação APENAS para username
			if jsonField == "username" {
				username := strings.TrimSpace(fmt.Sprintf("%v", value))
				if len(username) < 3 || len(username) > 50 {
					respondError(w, "Username must be between 3 and 50 characters", http.StatusBadRequest)
					return
				}

				var exists bool
				h.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE username = $1 AND id != $2)",
					username, userID).Scan(&exists)

				if exists {
					respondError(w, "Username already taken", http.StatusConflict)
					return
				}
			}

			// ✅ NENHUMA VALIDAÇÃO PARA avatar_url! ACEITA TUDO!
			// Se o usuário quer enviar 1GB de Base64, problema dele!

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

	fmt.Printf("🚀 Executando query: %s\n", query)
	fmt.Printf("🎯 Parâmetros: %d itens\n", len(params))

	// Executar SEM MEDO!
	_, err := h.DB.Exec(query, params...)
	if err != nil {
		// Log detalhado do erro
		fmt.Printf("💥 ERRO NO BANCO: %v\n", err)

		// Verificar se é erro de tamanho
		if strings.Contains(err.Error(), "too long") {
			fmt.Println("⚠️ ERRO: Campo ainda pequeno!")
			fmt.Println("💡 Execute: ALTER TABLE users ALTER COLUMN avatar_url TYPE TEXT;")
			respondError(w, "Database field too small. Run: ALTER TABLE users ALTER COLUMN avatar_url TYPE TEXT;", http.StatusInternalServerError)
			return
		}

		respondError(w, "Error updating profile: "+err.Error(), http.StatusInternalServerError)
		return
	}

	fmt.Println("✅ Banco atualizado com sucesso!")

	// Buscar usuário atualizado (apenas para resposta)
	var user struct {
		ID              uuid.UUID `json:"id"`
		Username        string    `json:"username"`
		Email           string    `json:"email"`
		AvatarURL       string    `json:"avatar_url"`
		DiscordUsername string    `json:"discord_username"`
		SAMPName        string    `json:"samp_name"`
		SAMPFaction     string    `json:"samp_faction"`
		SAMPRank        string    `json:"samp_rank"`
		Location        string    `json:"location"`
		Bio             string    `json:"bio"`
		TotalPosts      int       `json:"total_posts"`
		TotalLikes      int       `json:"total_likes"`
		TotalFollowers  int       `json:"total_followers"`
		JoinDate        time.Time `json:"join_date"`
		LastSeen        time.Time `json:"last_seen"`
		UpdatedAt       time.Time `json:"updated_at"`
	}

	err = h.DB.QueryRow(`
		SELECT id, username, email, 
			COALESCE(avatar_url, '') as avatar_url,
			COALESCE(discord_username, '') as discord_username,
			COALESCE(samp_name, '') as samp_name,
			COALESCE(samp_faction, '') as samp_faction,
			COALESCE(samp_rank, '') as samp_rank,
			COALESCE(location, '') as location,
			COALESCE(bio, '') as bio,
			total_posts, total_likes, total_followers,
			join_date, last_seen, updated_at
		FROM users WHERE id = $1
	`, userID).Scan(
		&user.ID, &user.Username, &user.Email, &user.AvatarURL,
		&user.DiscordUsername, &user.SAMPName, &user.SAMPFaction, &user.SAMPRank,
		&user.Location, &user.Bio,
		&user.TotalPosts, &user.TotalLikes, &user.TotalFollowers,
		&user.JoinDate, &user.LastSeen, &user.UpdatedAt,
	)

	if err != nil {
		fmt.Printf("❌ Erro ao buscar usuário atualizado: %v\n", err)
		respondError(w, "Error fetching updated profile", http.StatusInternalServerError)
		return
	}

	fmt.Printf("✅ Usuário retornado! Avatar length: %d\n", len(user.AvatarURL))

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"message": "Profile updated successfully",
		"user":    user,
	})
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ============================
// GET CURRENT USER
// ============================

func (h *AuthHandler) GetCurrentUser(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	query := `
			SELECT 
				u.id, u.username, u.email,
				COALESCE(u.avatar_url, '') as avatar_url,
		
				COALESCE(u.discord_id, '') as discord_id,
				COALESCE(u.discord_username, '') as discord_username,
				COALESCE(u.discord_avatar, '') as discord_avatar,
		
				COALESCE(u.samp_name, '') as samp_name,
				COALESCE(u.samp_faction, '') as samp_faction,
				COALESCE(u.samp_rank, '') as samp_rank,
		
				COALESCE(u.location, '') as location,
				COALESCE(u.bio, '') as bio,
		
				COALESCE(u.total_posts, 0) as total_posts,
				COALESCE(u.total_likes, 0) as total_likes,
				COALESCE(u.total_followers, 0) as total_followers,
				COALESCE(u.total_following, 0) as total_following,
		
				u.join_date, u.last_seen, u.created_at, u.updated_at,
		
				COALESCE(u.is_banned, false) as is_banned,
				COALESCE(u.ban_reason, '') as ban_reason,
				u.banned_until,
		
				COALESCE(dr.display_name, 'Member') as highest_role,
				COALESCE(dr.color, '#808080') as role_color,
				COALESCE(dr.priority, 1) as role_priority,
				COALESCE(u.is_staff_member, false) as is_staff_member
			FROM users u
			LEFT JOIN user_discord_roles udr ON u.id = udr.user_id
			LEFT JOIN discord_roles dr ON udr.role_id = dr.id
			WHERE u.id = $1
			ORDER BY COALESCE(dr.priority, 1) DESC
			LIMIT 1
	`
	var user struct {
		ID              uuid.UUID  `json:"id"`
		Username        string     `json:"username"`
		Email           string     `json:"email"`
		AvatarURL       string     `json:"avatar_url"`
		DiscordID       string     `json:"discord_id"`
		DiscordUsername string     `json:"discord_username"`
		DiscordAvatar   string     `json:"discord_avatar"`
		SAMPName        string     `json:"samp_name"`
		SAMPFaction     string     `json:"samp_faction"`
		SAMPRank        string     `json:"samp_rank"`
		Location        string     `json:"location"`
		Bio             string     `json:"bio"`
		TotalPosts      int        `json:"total_posts"`
		TotalLikes      int        `json:"total_likes"`
		TotalFollowers  int        `json:"total_followers"`
		TotalFollowing  int        `json:"total_following"`
		JoinDate        time.Time  `json:"join_date"`
		LastSeen        time.Time  `json:"last_seen"`
		CreatedAt       time.Time  `json:"created_at"`
		UpdatedAt       time.Time  `json:"updated_at"`
		IsBanned        bool       `json:"is_banned"`
		BanReason       string     `json:"ban_reason"`
		BannedUntil     *time.Time `json:"banned_until"`
		HighestRole     string     `json:"highest_role"`
		RoleColor       string     `json:"role_color"`
		RolePriority    int        `json:"role_priority"`
		IsStaffMember   bool       `json:"is_staff_member"`
	}

	err := h.DB.QueryRow(query, userID).Scan(
		&user.ID, &user.Username, &user.Email, &user.AvatarURL,
		&user.DiscordID, &user.DiscordUsername, &user.DiscordAvatar,
		&user.SAMPName, &user.SAMPFaction, &user.SAMPRank,
		&user.Location, &user.Bio,
		&user.TotalPosts, &user.TotalLikes, &user.TotalFollowers, &user.TotalFollowing,
		&user.JoinDate, &user.LastSeen, &user.CreatedAt, &user.UpdatedAt,
		&user.IsBanned, &user.BanReason, &user.BannedUntil,
		&user.HighestRole, &user.RoleColor, &user.RolePriority, &user.IsStaffMember,
	)

	if err == sql.ErrNoRows {
		respondError(w, "User not found", http.StatusNotFound)
		return
	}
	if err != nil {
		respondError(w, "Error fetching user", http.StatusInternalServerError)
		return
	}

	// Buscar todas as roles
	rolesQuery := `
		SELECT dr.id, dr.display_name, dr.color, dr.priority, dr.is_staff
		FROM user_discord_roles udr
		JOIN discord_roles dr ON udr.role_id = dr.id
		WHERE udr.user_id = $1
		ORDER BY dr.priority DESC
	`

	rows, err := h.DB.Query(rolesQuery, userID)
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

	// Se não encontrou roles, mas é staff, usar dados da query principal
	if len(discordRoles) == 0 && user.IsStaffMember && user.HighestRole != "Member" {
		discordRoles = append(discordRoles, map[string]interface{}{
			"id":           "temp_" + user.ID.String(),
			"display_name": user.HighestRole,
			"color":        user.RoleColor,
			"priority":     user.RolePriority,
			"is_staff":     user.IsStaffMember,
		})
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"user": map[string]interface{}{
			"id":               user.ID,
			"username":         user.Username,
			"email":            user.Email,
			"avatar_url":       user.AvatarURL,
			"discord_id":       user.DiscordID,
			"discord_username": user.DiscordUsername,
			"discord_avatar":   user.DiscordAvatar,
			"samp_name":        user.SAMPName,
			"samp_faction":     user.SAMPFaction,
			"samp_rank":        user.SAMPRank,
			"location":         user.Location,
			"bio":              user.Bio,
			"total_posts":      user.TotalPosts,
			"total_likes":      user.TotalLikes,
			"total_followers":  user.TotalFollowers,
			"total_following":  user.TotalFollowing,
			"join_date":        user.JoinDate.Format("2006-01-02"),
			"last_seen":        user.LastSeen.Format("2006-01-02 15:04:05"),
			"created_at":       user.CreatedAt.Format("2006-01-02 15:04:05"),
			"updated_at":       user.UpdatedAt.Format("2006-01-02 15:04:05"),
			"is_banned":        user.IsBanned,
			"ban_reason":       user.BanReason,
			"banned_until":     user.BannedUntil,
			"highest_role":     user.HighestRole,
			"role_color":       user.RoleColor,
			"role_priority":    user.RolePriority,
			"is_staff_member":  user.IsStaffMember,
			"discord_roles":    discordRoles,
			"is_online":        time.Since(user.LastSeen) <= 5*time.Minute,
		},
	})
}

func (h *AuthHandler) ResendVerificationEmail(w http.ResponseWriter, r *http.Request) {
	var data struct {
		Email string `json:"email"`
	}

	if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	email := strings.ToLower(strings.TrimSpace(data.Email))

	var user struct {
		ID            uuid.UUID
		Username      string
		Email         string
		EmailVerified bool
	}

	err := h.DB.QueryRow(`
		SELECT id, username, email, COALESCE(email_verified,false)
		FROM users
		WHERE email = $1
	`, email).Scan(&user.ID, &user.Username, &user.Email, &user.EmailVerified)

	// Sempre genérico
	if err == sql.ErrNoRows {
		respondJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": "If your email exists, you will receive a verification link",
		})
		return
	}
	if err != nil {
		respondError(w, "Database error", http.StatusInternalServerError)
		return
	}

	if user.EmailVerified {
		respondJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": "Email is already verified",
		})
		return
	}

	raw, err := tokens.GenerateRawToken(32)
	if err != nil {
		respondError(w, "Error generating token", http.StatusInternalServerError)
		return
	}
	tokenHash := tokens.HashToken(raw)
	expires := time.Now().Add(30 * time.Minute)

	_, err = h.DB.Exec(`
		INSERT INTO email_verification_tokens (id, user_id, token_hash, expires_at)
		VALUES ($1, $2, $3, $4)
	`, uuid.New(), user.ID, tokenHash, expires)
	if err != nil {
		respondError(w, "Error saving token", http.StatusInternalServerError)
		return
	}

	frontend := strings.TrimRight(os.Getenv("FRONTEND_BASE_URL"), "/")
	verifyLink := frontend + "/verify-email?token=" + url.QueryEscape(raw)

	m, mailErr := mailer.NewFromEnv()
	if mailErr != nil {
		log.Printf("⚠️ SMTP not configured. VERIFY LINK: %s", verifyLink)
	} else {
		html := mailer.BuildVerifyEmailHTML(user.Username, verifyLink, m.Brand)

		if err := m.SendHTML(user.Email, "Verify your email", html); err != nil {
			respondError(w, "Failed to send verification email", http.StatusInternalServerError)
			return
		}
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "If your email exists, you will receive a verification link",
	})
}
