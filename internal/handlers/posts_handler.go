package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type PostsHandler struct {
	DB *sql.DB
}

type PostDTO struct {
	ID           string `json:"id"`
	AuthorID     string `json:"author_id"`
	Username     string `json:"username"`
	AvatarURL    string `json:"avatar_url"`
	HighestRole  string `json:"highest_role"`
	RoleColor    string `json:"role_color"`
	RolePriority int    `json:"role_priority"`

	Content      string    `json:"content"`
	ImageURL     string    `json:"image_url"` // imagem ou gif do post
	LikeCount    int       `json:"like_count"`
	CommentCount int       `json:"comment_count"`
	CreatedAt    time.Time `json:"created_at"`
	LikedByMe    bool      `json:"liked_by_me,omitempty"`
}

type CommentDTO struct {
	ID        string `json:"id"`
	PostID    string `json:"post_id"`
	AuthorID  string `json:"author_id"`
	Username  string `json:"username"`
	AvatarURL string `json:"avatar_url"`

	Content   string    `json:"content"`
	GifURL    string    `json:"gif_url"`
	CreatedAt time.Time `json:"created_at"`
}

type createPostReq struct {
	Content  string `json:"content"`
	ImageURL string `json:"image_url"` // /uploads/xxx.png OR /uploads/xxx.gif OR external gif
}

type createCommentReq struct {
	Content string `json:"content"`
	GifURL  string `json:"gif_url"`
}

// 🔒 IDs de roles que podem apagar QUALQUER post/comment
var AllPostAccessRoleIDs = []string{
	"1220894568200015982",
	"1430281799518519464", // Server Manager
	"1251577139254530089", // Management Team
	"1221242416309207040", // Head of Staff
	"1283254739009667193", // Assistant Head of Staff
	"1430226732870537256", // Supervisor
	"1437406964207325295", // Ticket Manager
	"1437406998550282343", // Faction Organizer
	"1222029744258945104", // Senior Administrator
}

// =============== LIST POSTS (PUBLIC / AUTH OPTIONAL) ===============
func (h *PostsHandler) ListPosts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	if limit < 1 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	// se tiver auth, pega user_id para marcar is_liked
	var viewerID *uuid.UUID
	if v := r.Context().Value("user_id"); v != nil {
		id := v.(uuid.UUID)
		viewerID = &id
	}

	rows, err := h.DB.Query(`
		SELECT
			p.id::text,
			COALESCE(p.author_id::text,'') as author_id,
			p.content,
			COALESCE(p.image_url,'') as image_url,
			p.is_hidden,
			p.like_count,
			p.comment_count,
			p.created_at,
			p.updated_at,

			-- author (users)
			COALESCE(u.username,'Unknown') as username,
			COALESCE(u.avatar_url,'') as avatar_url,

			-- highest role (discord_roles)
			COALESCE(dr.display_name,'') as highest_role,
			COALESCE(dr.color,'') as role_color,
			COALESCE(dr.priority,0) as role_priority,

			-- is_liked (se viewer existir)
			CASE
				WHEN $3::uuid IS NULL THEN false
				ELSE EXISTS (
					SELECT 1 FROM post_likes pl
					WHERE pl.post_id = p.id AND pl.user_id = $3::uuid
				)
			END as is_liked
		FROM posts p
		LEFT JOIN users u ON u.id = p.author_id

		-- pega a role com maior priority
		LEFT JOIN LATERAL (
			SELECT dr.display_name, dr.color, dr.priority
			FROM user_discord_roles udr
			JOIN discord_roles dr ON dr.id = udr.role_id
			WHERE udr.user_id = p.author_id
			ORDER BY dr.priority DESC
			LIMIT 1
		) dr ON true

		WHERE p.is_hidden = false
		ORDER BY p.created_at DESC
		LIMIT $1 OFFSET $2
	`, limit, offset, viewerID)

	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	type author struct {
		ID           string `json:"id"`
		Username     string `json:"username"`
		AvatarURL    string `json:"avatar_url"`
		HighestRole  string `json:"highest_role"`
		RoleColor    string `json:"role_color"`
		RolePriority int    `json:"role_priority"`
	}

	type post struct {
		ID           string `json:"id"`
		AuthorID     string `json:"author_id"`
		Content      string `json:"content"`
		ImageURL     string `json:"image_url"`
		IsHidden     bool   `json:"is_hidden"`
		LikeCount    int    `json:"like_count"`
		CommentCount int    `json:"comment_count"`
		CreatedAt    string `json:"created_at"`
		UpdatedAt    string `json:"updated_at"`
		IsLiked      bool   `json:"is_liked"`
		Author       author `json:"author"`
	}

	posts := []post{}

	for rows.Next() {
		var (
			p                                           post
			imageURL                                    string
			created                                     time.Time
			updated                                     time.Time
			username, avatarURL, highestRole, roleColor string
			rolePriority                                int
		)

		err := rows.Scan(
			&p.ID, &p.AuthorID, &p.Content, &imageURL, &p.IsHidden,
			&p.LikeCount, &p.CommentCount, &created, &updated,
			&username, &avatarURL, &highestRole, &roleColor, &rolePriority,
			&p.IsLiked,
		)
		if err != nil {
			continue
		}

		p.ImageURL = imageURL
		p.CreatedAt = created.Format(time.RFC3339)
		p.UpdatedAt = updated.Format(time.RFC3339)

		p.Author = author{
			ID:           p.AuthorID,
			Username:     username,
			AvatarURL:    avatarURL,
			HighestRole:  highestRole,
			RoleColor:    roleColor,
			RolePriority: rolePriority,
		}

		posts = append(posts, p)
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
		"posts":   posts,
	})
}

func (h *PostsHandler) CreatePost(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)

	var body struct {
		Content  string  `json:"content"`
		ImageURL *string `json:"image_url"`
	}

	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		respondError(w, "Invalid body", http.StatusBadRequest)
		return
	}

	if body.Content == "" && (body.ImageURL == nil || *body.ImageURL == "") {
		respondError(w, "content or image_url required", http.StatusBadRequest)
		return
	}

	var id uuid.UUID
	var image sql.NullString
	if body.ImageURL != nil && *body.ImageURL != "" {
		image = sql.NullString{String: *body.ImageURL, Valid: true}
	}

	err := h.DB.QueryRow(`
		INSERT INTO posts (author_id, content, image_url)
		VALUES ($1,$2,$3)
		RETURNING id
		
	`, userID, body.Content, image).Scan(&id)
	err = h.DB.QueryRow(`
		INSERT INTO posts (author_id, content, image_url)
		VALUES ($1,$2,$3)
		RETURNING id
		
	`, userID, body.Content, image).Scan(&id)

	if err != nil {
		respondError(w, err.Error(), http.StatusBadRequest)
		return
	}

	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"success": true,
		"id":      id.String(),
	})
}

func (h *PostsHandler) DeletePost(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	id := mux.Vars(r)["id"]

	// ✅ regra: autor pode apagar o próprio post, ou staff pode apagar qualquer
	isStaff := h.canModerate(r)

	if !isStaff {
		var authorID *uuid.UUID
		err := h.DB.QueryRow(`SELECT author_id FROM posts WHERE id=$1::uuid`, id).Scan(&authorID)
		if err != nil || authorID == nil || *authorID != userID {
			respondError(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	_, err := h.DB.Exec(`DELETE FROM posts WHERE id=$1::uuid`, id)
	if err != nil {
		respondError(w, "Failed to delete post", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (h *PostsHandler) UnhidePost(w http.ResponseWriter, r *http.Request) {
	if !h.canModerate(r) {
		respondError(w, "Forbidden", http.StatusForbidden)
		return
	}
	id := mux.Vars(r)["id"]

	_, err := h.DB.Exec(`UPDATE posts SET is_hidden=false, updated_at=NOW() WHERE id=$1::uuid`, id)
	if err != nil {
		respondError(w, "Failed to unhide post", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"success": true})
}

func UserHasManagementPower(db *sql.DB, userID uuid.UUID, minPriority int) bool {
	var ok bool
	_ = db.QueryRow(`
		SELECT EXISTS (
			SELECT 1
			FROM user_discord_roles udr
			JOIN discord_roles dr ON dr.id = udr.role_id
			WHERE udr.user_id = $1 AND dr.priority >= $2
		)
	`, userID, minPriority).Scan(&ok)
	return ok
}

func (h *PostsHandler) LikePost(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	postID := mux.Vars(r)["id"]

	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// insere like (se já existir, ignora)
	_, err = tx.Exec(`
		INSERT INTO post_likes (post_id, user_id)
		VALUES ($1::uuid, $2)
		ON CONFLICT DO NOTHING;
	`, postID, userID)
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// atualiza contador baseado em quantos likes existem (simples e seguro)
	_, err = tx.Exec(`
		UPDATE posts
		SET like_count = (SELECT COUNT(*) FROM post_likes WHERE post_id = $1::uuid)
		WHERE id = $1::uuid;
	`, postID)
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := tx.Commit(); err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
	})
}

func (h *PostsHandler) UnlikePost(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	postID := mux.Vars(r)["id"]

	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	_, err = tx.Exec(`DELETE FROM post_likes WHERE post_id = $1::uuid AND user_id = $2`, postID, userID)
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_, err = tx.Exec(`
		UPDATE posts
		SET like_count = (SELECT COUNT(*) FROM post_likes WHERE post_id = $1::uuid)
		WHERE id = $1::uuid;
	`, postID)
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := tx.Commit(); err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
	})
}

func (h *PostsHandler) ListComments(w http.ResponseWriter, r *http.Request) {
	postID := mux.Vars(r)["id"]

	rows, err := h.DB.Query(`
		SELECT
			c.id::text,
			c.post_id::text,
			COALESCE(c.author_id::text,'') as author_id,
			COALESCE(u.username,'') as username,
			COALESCE(u.avatar_url,'') as avatar_url,
			COALESCE(c.content,'') as content,
			COALESCE(c.gif_url,'') as gif_url,
			c.created_at
		FROM post_comments c
		LEFT JOIN users u ON u.id = c.author_id
		WHERE c.post_id = $1::uuid
		  AND c.is_hidden = false
		ORDER BY c.created_at ASC;
	`, postID)

	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var comments []CommentDTO
	for rows.Next() {
		var c CommentDTO
		if err := rows.Scan(&c.ID, &c.PostID, &c.AuthorID, &c.Username, &c.AvatarURL, &c.Content, &c.GifURL, &c.CreatedAt); err != nil {
			continue
		}
		comments = append(comments, c)
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success":  true,
		"comments": comments,
	})
}

func (h *PostsHandler) CreateComment(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	postID := mux.Vars(r)["id"]

	var req createCommentReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	req.Content = strings.TrimSpace(req.Content)
	req.GifURL = strings.TrimSpace(req.GifURL)

	if req.Content == "" && req.GifURL == "" {
		respondError(w, "Comment needs content or gif_url", http.StatusBadRequest)
		return
	}
	if req.GifURL != "" && !isAllowedMedia(req.GifURL) {
		respondError(w, "Invalid gif_url (only image/gif links allowed)", http.StatusBadRequest)
		return
	}

	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	var id string
	err = tx.QueryRow(`
		INSERT INTO post_comments (post_id, author_id, content, gif_url)
		VALUES ($1::uuid, $2, $3, $4)
		RETURNING id::text;
	`, postID, userID, req.Content, req.GifURL).Scan(&id)

	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_, err = tx.Exec(`
		UPDATE posts
		SET comment_count = (SELECT COUNT(*) FROM post_comments WHERE post_id = $1::uuid)
		WHERE id = $1::uuid;
	`, postID)
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := tx.Commit(); err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"success":    true,
		"comment_id": id,
	})
}

func (h *PostsHandler) DeleteComment(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	postID := mux.Vars(r)["id"]
	commentID := mux.Vars(r)["commentId"]

	var authorID string
	err := h.DB.QueryRow(`
		SELECT COALESCE(author_id::text,'') FROM post_comments
		WHERE id::text = $1 AND post_id::text = $2
	`, commentID, postID).Scan(&authorID)

	if err == sql.ErrNoRows {
		respondError(w, "Comment not found", http.StatusNotFound)
		return
	}
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if authorID != userID.String() {
		isAllAccess, err := h.userHasAnyDiscordRole(userID, AllPostAccessRoleIDs)
		if err != nil {
			respondError(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if !isAllAccess {
			respondError(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	_, err = tx.Exec(`DELETE FROM post_comments WHERE id::text = $1 AND post_id::text = $2`, commentID, postID)
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_, err = tx.Exec(`
		UPDATE posts
		SET comment_count = (SELECT COUNT(*) FROM post_comments WHERE post_id = $1::uuid)
		WHERE id = $1::uuid;
	`, postID)
	if err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	if err := tx.Commit(); err != nil {
		respondError(w, err.Error(), http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"success": true,
	})
}

// =====================
// Helpers
// =====================

func (h *PostsHandler) userHasAnyDiscordRole(userID uuid.UUID, discordRoleIDs []string) (bool, error) {
	if len(discordRoleIDs) == 0 {
		return false, nil
	}

	rows, err := h.DB.Query(`
		SELECT dr.discord_role_id
		FROM user_discord_roles udr
		JOIN discord_roles dr ON dr.id = udr.role_id
		WHERE udr.user_id = $1
	`, userID)
	if err != nil {
		return false, err
	}
	defer rows.Close()

	roleSet := map[string]bool{}
	for _, id := range discordRoleIDs {
		roleSet[id] = true
	}

	for rows.Next() {
		var rid sql.NullString
		if err := rows.Scan(&rid); err != nil {
			continue
		}
		if rid.Valid && roleSet[rid.String] {
			return true, nil
		}
	}
	return false, nil
}

func isAllowedMedia(u string) bool {
	u = strings.TrimSpace(u)
	if u == "" {
		return true
	}

	// aceita uploads locais e links externos
	ext := strings.ToLower(path.Ext(strings.Split(u, "?")[0]))

	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
		return true
	default:
		return false
	}
}
func (h *PostsHandler) canModerate(r *http.Request) bool {
	// usa o mesmo esquema que já tens: role_priority no context
	rpAny := r.Context().Value("role_priority")
	rp, _ := rpAny.(int)
	// ✅ escolhe o corte que tu quiseres (ex: 300 = Moderator+)
	return rp >= 300
}
func (h *PostsHandler) HidePost(w http.ResponseWriter, r *http.Request) {
	if !h.canModerate(r) {
		respondError(w, "Forbidden", http.StatusForbidden)
		return
	}
	id := mux.Vars(r)["id"]

	_, err := h.DB.Exec(`UPDATE posts SET is_hidden=true, updated_at=NOW() WHERE id=$1::uuid`, id)
	if err != nil {
		respondError(w, "Failed to hide post", http.StatusInternalServerError)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"success": true})
}
