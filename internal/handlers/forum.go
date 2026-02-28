package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/lib/pq"

	_ "forum-backend/pkg/helpers"
	"forum-backend/pkg/notifications"
)

type ForumHandler struct {
	DB *sql.DB
}

// ============================
// CATEGORIES
// ============================

// GetCategories - Get all forum categories
func (h *ForumHandler) GetCategories(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id")
	var priority int = 0

	// Get user's highest role priority if authenticated
	if userID != nil {
		h.DB.QueryRow(`
            SELECT COALESCE(MAX(dr.priority), 0)
            FROM user_discord_roles udr
            JOIN discord_roles dr ON udr.role_id = dr.id
            WHERE udr.user_id = $1
        `, userID).Scan(&priority)
	}

	query := `
        SELECT id, name, description, slug, icon, color, 
               thread_count, is_hidden, min_role_priority,
               COALESCE(last_thread_at, created_at) as last_activity
        FROM categories 
        WHERE is_hidden = false AND min_role_priority <= $1
        ORDER BY display_order ASC
    `

	rows, err := h.DB.Query(query, priority)
	if err != nil {
		respondError(w, "Error fetching categories", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var categories []map[string]any
	for rows.Next() {
		var cat struct {
			ID              uuid.UUID `json:"id"`
			Name            string    `json:"name"`
			Description     string    `json:"description"`
			Slug            string    `json:"slug"`
			Icon            string    `json:"icon"`
			Color           string    `json:"color"`
			ThreadCount     int       `json:"thread_count"`
			IsHidden        bool      `json:"is_hidden"`
			MinRolePriority int       `json:"min_role_priority"`
			LastActivity    time.Time `json:"last_activity"`
		}

		err := rows.Scan(
			&cat.ID, &cat.Name, &cat.Description, &cat.Slug,
			&cat.Icon, &cat.Color, &cat.ThreadCount,
			&cat.IsHidden, &cat.MinRolePriority, &cat.LastActivity,
		)
		if err != nil {
			continue
		}

		// Get latest thread in category
		var latestThread struct {
			Title  string    `json:"title"`
			Slug   string    `json:"slug"`
			Time   time.Time `json:"time"`
			Author string    `json:"author"`
		}

		h.DB.QueryRow(`
            SELECT t.title, t.slug, t.created_at, u.username
            FROM threads t
            JOIN users u ON t.author_id = u.id
            WHERE t.category_id = $1 AND t.is_hidden = false
            ORDER BY t.created_at DESC
            LIMIT 1
        `, cat.ID).Scan(&latestThread.Title, &latestThread.Slug, &latestThread.Time, &latestThread.Author)

		categories = append(categories, map[string]any{
			"id":                cat.ID.String(),
			"name":              cat.Name,
			"description":       cat.Description,
			"slug":              cat.Slug,
			"icon":              cat.Icon,
			"color":             cat.Color,
			"thread_count":      cat.ThreadCount,
			"min_role_required": cat.MinRolePriority,
			"last_activity":     cat.LastActivity.Format("2006-01-02 15:04:05"),
			"latest_thread": map[string]any{
				"title":  latestThread.Title,
				"slug":   latestThread.Slug,
				"time":   latestThread.Time.Format("15:04"),
				"author": latestThread.Author,
				"url":    fmt.Sprintf("/api/v1/forum/threads/%s", latestThread.Slug),
			},
			"urls": map[string]string{
				"self":        fmt.Sprintf("/api/v1/forum/categories/%s", cat.Slug),
				"threads":     fmt.Sprintf("/api/v1/forum/categories/%s/threads", cat.Slug),
				"post_thread": fmt.Sprintf("/api/v1/forum/categories/%s/threads", cat.Slug),
			},
		})
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success":    true,
		"count":      len(categories),
		"categories": categories,
	})
}

// GetCategory - Get single category with threads
func (h *ForumHandler) GetCategory(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	slug := vars["slug"]

	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	limit, _ := strconv.Atoi(query.Get("limit"))
	sort := query.Get("sort") // "new", "top", "active"

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit

	// Get category info
	var category struct {
		ID          uuid.UUID `json:"id"`
		Name        string    `json:"name"`
		Description string    `json:"description"`
		Slug        string    `json:"slug"`
		Icon        string    `json:"icon"`
		Color       string    `json:"color"`
		ThreadCount int       `json:"thread_count"`
		IsLocked    bool      `json:"is_locked"`
		IsHidden    bool      `json:"is_hidden"`
	}

	err := h.DB.QueryRow(`
        SELECT id, name, description, slug, icon, color, thread_count, is_locked, is_hidden
        FROM categories WHERE slug = $1
    `, slug).Scan(
		&category.ID, &category.Name, &category.Description, &category.Slug,
		&category.Icon, &category.Color, &category.ThreadCount,
		&category.IsLocked, &category.IsHidden,
	)

	if err == sql.ErrNoRows {
		respondError(w, "Category not found", http.StatusNotFound)
		return
	}

	if category.IsHidden {
		respondError(w, "Category is hidden", http.StatusForbidden)
		return
	}

	// Build thread query based on sort
	threadQuery := `
        SELECT t.id, t.title, t.slug, LEFT(t.content, 200) as preview,
               t.view_count, t.reply_count, t.like_count,
               t.created_at, t.is_pinned, t.is_locked,
               u.id as author_id, u.username, u.avatar_url,
               COALESCE(r.last_reply_at, t.created_at) as last_activity
        FROM threads t
        JOIN users u ON t.author_id = u.id
        LEFT JOIN (
            SELECT thread_id, MAX(created_at) as last_reply_at
            FROM replies 
            WHERE is_hidden = false
            GROUP BY thread_id
        ) r ON t.id = r.thread_id
        WHERE t.category_id = $1 AND t.is_hidden = false
    `

	// Add sorting
	switch sort {
	case "top":
		threadQuery += " ORDER BY t.like_count DESC, last_activity DESC"
	case "active":
		threadQuery += " ORDER BY last_activity DESC"
	default: // "new"
		threadQuery += " ORDER BY t.is_pinned DESC, t.created_at DESC"
	}

	threadQuery += fmt.Sprintf(" LIMIT $2 OFFSET $3")

	rows, err := h.DB.Query(threadQuery, category.ID, limit, offset)
	if err != nil {
		respondError(w, "Error fetching threads", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var threads []map[string]any
	for rows.Next() {
		var thread struct {
			ID           uuid.UUID `json:"id"`
			Title        string    `json:"title"`
			Slug         string    `json:"slug"`
			Preview      string    `json:"preview"`
			ViewCount    int       `json:"view_count"`
			ReplyCount   int       `json:"reply_count"`
			LikeCount    int       `json:"like_count"`
			CreatedAt    time.Time `json:"created_at"`
			IsPinned     bool      `json:"is_pinned"`
			IsLocked     bool      `json:"is_locked"`
			AuthorID     uuid.UUID `json:"author_id"`
			AuthorName   string    `json:"author_name"`
			AuthorAvatar string    `json:"author_avatar"`
			LastActivity time.Time `json:"last_activity"`
		}

		err := rows.Scan(
			&thread.ID, &thread.Title, &thread.Slug, &thread.Preview,
			&thread.ViewCount, &thread.ReplyCount, &thread.LikeCount,
			&thread.CreatedAt, &thread.IsPinned, &thread.IsLocked,
			&thread.AuthorID, &thread.AuthorName, &thread.AuthorAvatar,
			&thread.LastActivity,
		)
		if err != nil {
			continue
		}

		// Get last reply info
		var lastReply struct {
			AuthorName string    `json:"author_name"`
			Time       time.Time `json:"time"`
		}

		h.DB.QueryRow(`
            SELECT u.username, r.created_at
            FROM replies r
            JOIN users u ON r.author_id = u.id
            WHERE r.thread_id = $1 AND r.is_hidden = false
            ORDER BY r.created_at DESC
            LIMIT 1
        `, thread.ID).Scan(&lastReply.AuthorName, &lastReply.Time)

		threads = append(threads, map[string]any{
			"id":    thread.ID.String(),
			"title": thread.Title,
			"slug":  thread.Slug,
			"preview": thread.Preview + (func() string {
				if len(thread.Preview) == 200 {
					return "..."
				} else {
					return ""
				}
			}()),
			"view_count":  thread.ViewCount,
			"reply_count": thread.ReplyCount,
			"like_count":  thread.LikeCount,
			"created_at":  thread.CreatedAt.Format("2006-01-02 15:04:05"),
			"created_ago": timeSince(thread.CreatedAt),
			"is_pinned":   thread.IsPinned,
			"is_locked":   thread.IsLocked,
			"author": map[string]any{
				"id":       thread.AuthorID.String(),
				"username": thread.AuthorName,
				"avatar":   thread.AuthorAvatar,
				"url":      fmt.Sprintf("/api/v1/users/%s", thread.AuthorID),
			},
			"last_activity": thread.LastActivity.Format("2006-01-02 15:04:05"),
			"last_reply": map[string]any{
				"author": lastReply.AuthorName,
				"time":   lastReply.Time.Format("2006-01-02 15:04:05"),
				"ago":    timeSince(lastReply.Time),
			},
			"url": fmt.Sprintf("/api/v1/forum/threads/%s", thread.Slug),
		})
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"category": map[string]any{
			"id":           category.ID.String(),
			"name":         category.Name,
			"description":  category.Description,
			"slug":         category.Slug,
			"icon":         category.Icon,
			"color":        category.Color,
			"thread_count": category.ThreadCount,
			"is_locked":    category.IsLocked,
		},
		"threads": threads,
		"pagination": map[string]any{
			"page":  page,
			"limit": limit,
			"total": category.ThreadCount,
			"pages": (category.ThreadCount + limit - 1) / limit,
		},
		"sorting": map[string]any{
			"current": sort,
			"options": []string{"new", "active", "top"},
		},
	})
}

// ============================
// THREADS
// ============================

// CreateThread - Create new thread
func (h *ForumHandler) CreateThread(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	categorySlug := vars["slug"]

	var threadData struct {
		Title   string   `json:"title"`
		Content string   `json:"content"`
		Tags    []string `json:"tags,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&threadData); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Validate
	if strings.TrimSpace(threadData.Title) == "" || len(threadData.Title) < 3 {
		respondError(w, "Title must be at least 3 characters", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(threadData.Content) == "" || len(threadData.Content) < 10 {
		respondError(w, "Content must be at least 10 characters", http.StatusBadRequest)
		return
	}

	// Get category
	var category struct {
		ID              uuid.UUID `json:"id"`
		IsLocked        bool      `json:"is_locked"`
		MinRolePriority int       `json:"min_role_priority"`
	}

	err := h.DB.QueryRow(`
        SELECT id, is_locked, min_role_priority
        FROM categories WHERE slug = $1
    `, categorySlug).Scan(&category.ID, &category.IsLocked, &category.MinRolePriority)

	if err == sql.ErrNoRows {
		respondError(w, "Category not found", http.StatusNotFound)
		return
	}

	if category.IsLocked {
		respondError(w, "Category is locked", http.StatusForbidden)
		return
	}

	// Check user's role priority
	var userPriority int
	h.DB.QueryRow(`
        SELECT COALESCE(MAX(dr.priority), 0)
        FROM user_discord_roles udr
        JOIN discord_roles dr ON udr.role_id = dr.id
        WHERE udr.user_id = $1
    `, userID).Scan(&userPriority)

	if userPriority < category.MinRolePriority {
		respondError(w, "Insufficient permissions to post in this category", http.StatusForbidden)
		return
	}

	// Generate slug
	slug := generateSlug(threadData.Title)

	// Start transaction
	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Error starting transaction", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Create thread
	threadID := uuid.New()
	_, err = tx.Exec(`
        INSERT INTO threads (id, title, slug, content, author_id, category_id, tags, created_at, updated_at)
        VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW())
    `, threadID, threadData.Title, slug, threadData.Content, userID, category.ID, pq.Array(threadData.Tags))

	if err != nil {
		// Check for duplicate slug
		if strings.Contains(err.Error(), "duplicate key") {
			// Add timestamp to make slug unique
			slug = slug + "-" + strconv.FormatInt(time.Now().Unix(), 10)
			_, err = tx.Exec(`
                INSERT INTO threads (id, title, slug, content, author_id, category_id, tags, created_at, updated_at)
                VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW())
            `, threadID, threadData.Title, slug, threadData.Content, userID, category.ID, pq.Array(threadData.Tags))

			if err != nil {
				respondError(w, "Error creating thread: "+err.Error(), http.StatusInternalServerError)
				return
			}
		} else {
			respondError(w, "Error creating thread: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	// Update category thread count
	_, err = tx.Exec(`
        UPDATE categories 
        SET thread_count = thread_count + 1, last_thread_at = NOW()
        WHERE id = $1
    `, category.ID)

	if err != nil {
		respondError(w, "Error updating category", http.StatusInternalServerError)
		return
	}

	// Update user post count
	_, err = tx.Exec("UPDATE users SET total_posts = total_posts + 1 WHERE id = $1", userID)
	if err != nil {
		respondError(w, "Error updating user stats", http.StatusInternalServerError)
		return
	}

	// Subscribe user to thread
	_, err = tx.Exec("INSERT INTO thread_subscriptions (user_id, thread_id) VALUES ($1, $2)", userID, threadID)
	// Ignore error if already subscribed

	if err := tx.Commit(); err != nil {
		respondError(w, "Error committing transaction", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"message": "Thread created successfully",
		"thread": map[string]any{
			"id":            threadID.String(),
			"title":         threadData.Title,
			"slug":          slug,
			"url":           fmt.Sprintf("/api/v1/forum/threads/%s", slug),
			"author_id":     userID.String(),
			"category_slug": categorySlug,
			"created_at":    time.Now().Format(time.RFC3339),
		},
	})
}

// GetThread - Get single thread with replies
func (h *ForumHandler) GetThread(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	slug := vars["slug"]

	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	limit, _ := strconv.Atoi(query.Get("limit"))

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit

	// Get thread details
	var thread struct {
		ID         uuid.UUID `json:"id"`
		Title      string    `json:"title"`
		Slug       string    `json:"slug"`
		Content    string    `json:"content"`
		ViewCount  int       `json:"view_count"`
		ReplyCount int       `json:"reply_count"`
		LikeCount  int       `json:"like_count"`
		CreatedAt  time.Time `json:"created_at"`
		UpdatedAt  time.Time `json:"updated_at"`
		IsPinned   bool      `json:"is_pinned"`
		IsLocked   bool      `json:"is_locked"`
		IsHidden   bool      `json:"is_hidden"`
		Tags       []string  `json:"tags"`

		AuthorID       uuid.UUID `json:"author_id"`
		AuthorName     string    `json:"author_name"`
		AuthorAvatar   string    `json:"author_avatar"`
		AuthorPosts    int       `json:"author_posts"`
		AuthorJoinDate time.Time `json:"author_join_date"`

		CategoryID    uuid.UUID `json:"category_id"`
		CategoryName  string    `json:"category_name"`
		CategorySlug  string    `json:"category_slug"`
		CategoryIcon  string    `json:"category_icon"`
		CategoryColor string    `json:"category_color"`
	}

	err := h.DB.QueryRow(`
        SELECT 
            t.id, t.title, t.slug, t.content, t.view_count, t.reply_count, t.like_count,
            t.created_at, t.updated_at, t.is_pinned, t.is_locked, t.is_hidden, t.tags,
            u.id as author_id, u.username as author_name, u.avatar_url as author_avatar,
            u.total_posts as author_posts, u.join_date as author_join_date,
            c.id as category_id, c.name as category_name, c.slug as category_slug,
            c.icon as category_icon, c.color as category_color
        FROM threads t
        JOIN users u ON t.author_id = u.id
        JOIN categories c ON t.category_id = c.id
        WHERE t.slug = $1
    `, slug).Scan(
		&thread.ID, &thread.Title, &thread.Slug, &thread.Content,
		&thread.ViewCount, &thread.ReplyCount, &thread.LikeCount,
		&thread.CreatedAt, &thread.UpdatedAt, &thread.IsPinned, &thread.IsLocked, &thread.IsHidden,
		pq.Array(&thread.Tags),
		&thread.AuthorID, &thread.AuthorName, &thread.AuthorAvatar,
		&thread.AuthorPosts, &thread.AuthorJoinDate,
		&thread.CategoryID, &thread.CategoryName, &thread.CategorySlug,
		&thread.CategoryIcon, &thread.CategoryColor,
	)

	if err == sql.ErrNoRows {
		respondError(w, "Thread not found", http.StatusNotFound)
		return
	}

	if thread.IsHidden {
		respondError(w, "Thread is hidden", http.StatusForbidden)
		return
	}

	// Increment view count
	userID := r.Context().Value("user_id")
	var ip string
	if remoteAddr := r.RemoteAddr; remoteAddr != "" {
		ip = strings.Split(remoteAddr, ":")[0]
	}

	go func() {
		// Update view count
		h.DB.Exec("UPDATE threads SET view_count = view_count + 1 WHERE id = $1", thread.ID)

		// Record view
		if userID != nil {
			h.DB.Exec(`
                INSERT INTO thread_views (thread_id, user_id, ip_address)
                VALUES ($1, $2, $3)
                ON CONFLICT DO NOTHING
            `, thread.ID, userID, ip)
		} else {
			h.DB.Exec(`
                INSERT INTO thread_views (thread_id, ip_address)
                VALUES ($1, $2)
                ON CONFLICT DO NOTHING
            `, thread.ID, ip)
		}
	}()

	// Get replies
	repliesQuery := `
        SELECT r.id, r.content, r.created_at, r.updated_at, r.like_count,
               r.is_hidden, r.is_deleted,
               u.id as author_id, u.username as author_name, u.avatar_url as author_avatar,
               u.total_posts as author_posts, u.join_date as author_join_date
        FROM replies r
        JOIN users u ON r.author_id = u.id
        WHERE r.thread_id = $1 AND r.is_hidden = false
        ORDER BY r.created_at ASC
        LIMIT $2 OFFSET $3
    `

	rows, err := h.DB.Query(repliesQuery, thread.ID, limit, offset)
	if err != nil {
		respondError(w, "Error fetching replies", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var replies []map[string]any
	for rows.Next() {
		var reply struct {
			ID        uuid.UUID `json:"id"`
			Content   string    `json:"content"`
			CreatedAt time.Time `json:"created_at"`
			UpdatedAt time.Time `json:"updated_at"`
			LikeCount int       `json:"like_count"`
			IsHidden  bool      `json:"is_hidden"`
			IsDeleted bool      `json:"is_deleted"`

			AuthorID       uuid.UUID `json:"author_id"`
			AuthorName     string    `json:"author_name"`
			AuthorAvatar   string    `json:"author_avatar"`
			AuthorPosts    int       `json:"author_posts"`
			AuthorJoinDate time.Time `json:"author_join_date"`
		}

		err := rows.Scan(
			&reply.ID, &reply.Content, &reply.CreatedAt, &reply.UpdatedAt,
			&reply.LikeCount, &reply.IsHidden, &reply.IsDeleted,
			&reply.AuthorID, &reply.AuthorName, &reply.AuthorAvatar,
			&reply.AuthorPosts, &reply.AuthorJoinDate,
		)
		if err != nil {
			continue
		}

		replies = append(replies, map[string]any{
			"id":          reply.ID.String(),
			"content":     reply.Content,
			"created_at":  reply.CreatedAt.Format("2006-01-02 15:04:05"),
			"updated_at":  reply.UpdatedAt.Format("2006-01-02 15:04:05"),
			"created_ago": timeSince(reply.CreatedAt),
			"like_count":  reply.LikeCount,
			"is_edited":   !reply.CreatedAt.Equal(reply.UpdatedAt),
			"is_deleted":  reply.IsDeleted,
			"author": map[string]any{
				"id":        reply.AuthorID.String(),
				"username":  reply.AuthorName,
				"avatar":    reply.AuthorAvatar,
				"posts":     reply.AuthorPosts,
				"join_date": reply.AuthorJoinDate.Format("2006-01-02"),
				"join_days": int(time.Since(reply.AuthorJoinDate).Hours() / 24),
				"url":       fmt.Sprintf("/api/v1/users/%s", reply.AuthorID),
			},
		})
	}

	// Check if user liked this thread
	var userLiked bool
	if userID != nil {
		h.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM likes WHERE user_id = $1 AND thread_id = $2)",
			userID, thread.ID).Scan(&userLiked)
	}

	// Check if user is subscribed
	var userSubscribed bool
	if userID != nil {
		h.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM thread_subscriptions WHERE user_id = $1 AND thread_id = $2)",
			userID, thread.ID).Scan(&userSubscribed)
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"thread": map[string]any{
			"id":          thread.ID.String(),
			"title":       thread.Title,
			"slug":        thread.Slug,
			"content":     thread.Content,
			"view_count":  thread.ViewCount,
			"reply_count": thread.ReplyCount,
			"like_count":  thread.LikeCount,
			"created_at":  thread.CreatedAt.Format("2006-01-02 15:04:05"),
			"updated_at":  thread.UpdatedAt.Format("2006-01-02 15:04:05"),
			"created_ago": timeSince(thread.CreatedAt),
			"is_pinned":   thread.IsPinned,
			"is_locked":   thread.IsLocked,
			"tags":        thread.Tags,
			"author": map[string]any{
				"id":        thread.AuthorID.String(),
				"username":  thread.AuthorName,
				"avatar":    thread.AuthorAvatar,
				"posts":     thread.AuthorPosts,
				"join_date": thread.AuthorJoinDate.Format("2006-01-02"),
				"join_days": int(time.Since(thread.AuthorJoinDate).Hours() / 24),
				"url":       fmt.Sprintf("/api/v1/users/%s", thread.AuthorID),
			},
			"category": map[string]any{
				"id":    thread.CategoryID.String(),
				"name":  thread.CategoryName,
				"slug":  thread.CategorySlug,
				"icon":  thread.CategoryIcon,
				"color": thread.CategoryColor,
				"url":   fmt.Sprintf("/api/v1/forum/categories/%s", thread.CategorySlug),
			},
			"user_interaction": map[string]any{
				"liked":      userLiked,
				"subscribed": userSubscribed,
				"can_edit":   userID != nil && (userID.(uuid.UUID) == thread.AuthorID),
				"can_delete": userID != nil && (userID.(uuid.UUID) == thread.AuthorID),
				"can_reply":  !thread.IsLocked,
			},
			"urls": map[string]string{
				"self":      fmt.Sprintf("/api/v1/forum/threads/%s", thread.Slug),
				"replies":   fmt.Sprintf("/api/v1/forum/threads/%s/replies", thread.Slug),
				"like":      fmt.Sprintf("/api/v1/forum/threads/%s/like", thread.Slug),
				"subscribe": fmt.Sprintf("/api/v1/forum/threads/%s/subscribe", thread.Slug),
				"category":  fmt.Sprintf("/api/v1/forum/categories/%s", thread.CategorySlug),
				"author":    fmt.Sprintf("/api/v1/users/%s", thread.AuthorID),
			},
		},
		"replies": replies,
		"pagination": map[string]any{
			"page":     page,
			"limit":    limit,
			"total":    thread.ReplyCount,
			"pages":    (thread.ReplyCount + limit - 1) / limit,
			"has_more": offset+len(replies) < thread.ReplyCount,
		},
	})
}

// CreateReply - Add reply to thread
func (h *ForumHandler) CreateReply(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	threadSlug := vars["slug"]

	var replyData struct {
		Content  string     `json:"content"`
		ParentID *uuid.UUID `json:"parent_id,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&replyData); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(replyData.Content) == "" || len(replyData.Content) < 2 {
		respondError(w, "Reply must be at least 2 characters", http.StatusBadRequest)
		return
	}

	// Get thread
	var thread struct {
		ID       uuid.UUID `json:"id"`
		IsLocked bool      `json:"is_locked"`
		AuthorID uuid.UUID `json:"author_id"`
	}

	err := h.DB.QueryRow(`
        SELECT id, is_locked, author_id
        FROM threads WHERE slug = $1 AND is_hidden = false
    `, threadSlug).Scan(&thread.ID, &thread.IsLocked, &thread.AuthorID)

	if err == sql.ErrNoRows {
		respondError(w, "Thread not found", http.StatusNotFound)
		return
	}

	if thread.IsLocked {
		respondError(w, "Thread is locked", http.StatusForbidden)
		return
	}

	// Validate parent reply if provided
	if replyData.ParentID != nil {
		var parentExists bool
		h.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM replies WHERE id = $1 AND thread_id = $2)",
			replyData.ParentID, thread.ID).Scan(&parentExists)

		if !parentExists {
			respondError(w, "Parent reply not found", http.StatusBadRequest)
			return
		}
	}

	// Start transaction
	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Error starting transaction", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Create reply
	replyID := uuid.New()
	_, err = tx.Exec(`
        INSERT INTO replies (id, thread_id, author_id, content, parent_id, created_at, updated_at)
        VALUES ($1, $2, $3, $4, $5, NOW(), NOW())
    `, replyID, thread.ID, userID, replyData.Content, replyData.ParentID)
	var threadAuthorID uuid.UUID
	h.DB.QueryRow("SELECT author_id FROM threads WHERE id = $1", thread.ID).Scan(&threadAuthorID)
	notifications.CreateNotification(h.DB, threadAuthorID, "thread_reply", "New Reply",
		cleanUsername("Check by your self")+" replied to your thread: "+"Unknown", &replyID, "thread")
	if err != nil {
		respondError(w, "Error creating reply: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Update thread reply count and last reply
	_, err = tx.Exec(`
        UPDATE threads 
        SET reply_count = reply_count + 1, 
            last_reply_at = NOW(),
            last_reply_by = $1,
            updated_at = NOW()
        WHERE id = $2
    `, userID, thread.ID)

	if err != nil {
		respondError(w, "Error updating thread", http.StatusInternalServerError)
		return
	}

	// Update user post count
	_, err = tx.Exec("UPDATE users SET total_posts = total_posts + 1 WHERE id = $1", userID)
	if err != nil {
		respondError(w, "Error updating user stats", http.StatusInternalServerError)
		return
	}

	// Notify thread author (if not replying to own thread)
	if userID != thread.AuthorID {
		_, err = tx.Exec(`
            INSERT INTO notifications (user_id, type, title, message, related_id, related_type)
            VALUES ($1, 'thread_reply', 'New Reply', $2 || ' replied to your thread', $3, 'thread')
        `, thread.AuthorID, r.Context().Value("username").(string), thread.ID)
		// Ignore error
	}

	// Notify parent reply author if this is a nested reply
	if replyData.ParentID != nil {
		var parentAuthorID uuid.UUID
		tx.QueryRow("SELECT author_id FROM replies WHERE id = $1", replyData.ParentID).Scan(&parentAuthorID)

		if parentAuthorID != userID && parentAuthorID != thread.AuthorID {
			_, err = tx.Exec(`
                INSERT INTO notifications (user_id, type, title, message, related_id, related_type)
                VALUES ($1, 'reply_reply', 'Reply to Your Comment', $2 || ' replied to your comment', $3, 'reply')
            `, parentAuthorID, r.Context().Value("username").(string), replyID)
		}
	}

	// Subscribe user to thread if not already
	_, err = tx.Exec(`
        INSERT INTO thread_subscriptions (user_id, thread_id)
        VALUES ($1, $2)
        ON CONFLICT DO NOTHING
    `, userID, thread.ID)

	if err := tx.Commit(); err != nil {
		respondError(w, "Error committing transaction", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusCreated, map[string]any{
		"success": true,
		"message": "Reply posted successfully",
		"reply": map[string]any{
			"id":          replyID.String(),
			"content":     replyData.Content,
			"thread_id":   thread.ID.String(),
			"thread_slug": threadSlug,
			"parent_id":   replyData.ParentID,
			"author_id":   userID.String(),
			"created_at":  time.Now().Format(time.RFC3339),
			"url":         fmt.Sprintf("/api/v1/forum/threads/%s#reply-%s", threadSlug, replyID),
		},
	})
}

// LikeThread - Like/unlike a thread
func (h *ForumHandler) LikeThread(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	threadSlug := vars["slug"]

	// Get thread ID
	var threadID uuid.UUID
	err := h.DB.QueryRow("SELECT id FROM threads WHERE slug = $1 AND is_hidden = false", threadSlug).
		Scan(&threadID)

	if err == sql.ErrNoRows {
		respondError(w, "Thread not found", http.StatusNotFound)
		return
	}

	// Check if already liked
	var alreadyLiked bool
	h.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM likes WHERE user_id = $1 AND thread_id = $2)",
		userID, threadID).Scan(&alreadyLiked)

	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Error starting transaction", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	if alreadyLiked {
		// Unlike
		_, err = tx.Exec("DELETE FROM likes WHERE user_id = $1 AND thread_id = $2", userID, threadID)
		if err != nil {
			respondError(w, "Error unliking thread", http.StatusInternalServerError)
			return
		}

		_, err = tx.Exec("UPDATE threads SET like_count = like_count - 1 WHERE id = $1", threadID)
		if err != nil {
			respondError(w, "Error updating thread likes", http.StatusInternalServerError)
			return
		}

		_, err = tx.Exec("UPDATE users SET total_likes = total_likes - 1 WHERE id = (SELECT author_id FROM threads WHERE id = $1)", threadID)
		// Ignore error

		if err := tx.Commit(); err != nil {
			respondError(w, "Error committing transaction", http.StatusInternalServerError)
			return
		}

		respondJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": "Thread unliked",
			"liked":   false,
			"likes":   "decreased",
		})
	} else {
		// Like
		_, err = tx.Exec("INSERT INTO likes (user_id, thread_id) VALUES ($1, $2)", userID, threadID)
		if err != nil {
			respondError(w, "Error liking thread", http.StatusInternalServerError)
			return
		}

		_, err = tx.Exec("UPDATE threads SET like_count = like_count + 1 WHERE id = $1", threadID)
		if err != nil {
			respondError(w, "Error updating thread likes", http.StatusInternalServerError)
			return
		}

		_, err = tx.Exec("UPDATE users SET total_likes = total_likes + 1 WHERE id = (SELECT author_id FROM threads WHERE id = $1)", threadID)
		// Ignore error

		// Notify thread author (if not liking own thread)
		var threadAuthorID uuid.UUID
		tx.QueryRow("SELECT author_id FROM threads WHERE id = $1", threadID).Scan(&threadAuthorID)

		if threadAuthorID != userID {
			_, err = tx.Exec(`
                INSERT INTO notifications (user_id, type, title, message, related_id, related_type)
                VALUES ($1, 'thread_like', 'New Like', $2 || ' liked your thread', $3, 'thread')
            `, threadAuthorID, r.Context().Value("username").(string), threadID)
		}

		if err := tx.Commit(); err != nil {
			respondError(w, "Error committing transaction", http.StatusInternalServerError)
			return
		}

		respondJSON(w, http.StatusOK, map[string]any{
			"success": true,
			"message": "Thread liked",
			"liked":   true,
			"likes":   "increased",
		})
	}
}

// SubscribeThread - Subscribe/unsubscribe to thread
func (h *ForumHandler) SubscribeThread(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	threadSlug := vars["slug"]

	// Get thread ID
	var threadID uuid.UUID
	err := h.DB.QueryRow("SELECT id FROM threads WHERE slug = $1 AND is_hidden = false", threadSlug).
		Scan(&threadID)

	if err == sql.ErrNoRows {
		respondError(w, "Thread not found", http.StatusNotFound)
		return
	}

	// Check if already subscribed
	var alreadySubscribed bool
	h.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM thread_subscriptions WHERE user_id = $1 AND thread_id = $2)",
		userID, threadID).Scan(&alreadySubscribed)

	if alreadySubscribed {
		// Unsubscribe
		_, err = h.DB.Exec("DELETE FROM thread_subscriptions WHERE user_id = $1 AND thread_id = $2",
			userID, threadID)
		if err != nil {
			respondError(w, "Error unsubscribing", http.StatusInternalServerError)
			return
		}

		respondJSON(w, http.StatusOK, map[string]any{
			"success":    true,
			"message":    "Unsubscribed from thread",
			"subscribed": false,
		})
	} else {
		// Subscribe
		_, err = h.DB.Exec("INSERT INTO thread_subscriptions (user_id, thread_id) VALUES ($1, $2)",
			userID, threadID)
		if err != nil {
			respondError(w, "Error subscribing", http.StatusInternalServerError)
			return
		}

		respondJSON(w, http.StatusOK, map[string]any{
			"success":    true,
			"message":    "Subscribed to thread",
			"subscribed": true,
		})
	}
}

// UpdateThread - Update thread (author only)
func (h *ForumHandler) UpdateThread(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	threadSlug := vars["slug"]

	var updateData struct {
		Title   *string  `json:"title,omitempty"`
		Content *string  `json:"content,omitempty"`
		Tags    []string `json:"tags,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&updateData); err != nil {
		respondError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Get thread and verify ownership
	var thread struct {
		ID       uuid.UUID `json:"id"`
		AuthorID uuid.UUID `json:"author_id"`
		IsLocked bool      `json:"is_locked"`
	}

	err := h.DB.QueryRow(`
        SELECT id, author_id, is_locked
        FROM threads WHERE slug = $1 AND is_hidden = false
    `, threadSlug).Scan(&thread.ID, &thread.AuthorID, &thread.IsLocked)

	if err == sql.ErrNoRows {
		respondError(w, "Thread not found", http.StatusNotFound)
		return
	}

	if thread.AuthorID != userID {
		// Check if user has moderation permissions
		var canModerate bool
		h.DB.QueryRow(`
            SELECT EXISTS(
                SELECT 1 FROM user_discord_roles udr
                JOIN discord_roles dr ON udr.role_id = dr.id
                JOIN role_permissions rp ON dr.id = rp.role_id
                JOIN permissions p ON rp.permission_id = p.id
                WHERE udr.user_id = $1 AND p.code = 'mod.edit_any' AND rp.is_granted = true
            )
        `, userID).Scan(&canModerate)

		if !canModerate {
			respondError(w, "Not authorized to edit this thread", http.StatusForbidden)
			return
		}
	}

	if thread.IsLocked {
		respondError(w, "Thread is locked", http.StatusForbidden)
		return
	}

	// Build update query
	query := "UPDATE threads SET "
	params := []any{}
	paramCount := 1

	if updateData.Title != nil && *updateData.Title != "" {
		if len(*updateData.Title) < 3 {
			respondError(w, "Title must be at least 3 characters", http.StatusBadRequest)
			return
		}
		query += "title = $" + strconv.Itoa(paramCount) + ", "
		params = append(params, *updateData.Title)
		paramCount++

		// Update slug if title changed
		newSlug := generateSlug(*updateData.Title)
		query += "slug = $" + strconv.Itoa(paramCount) + ", "
		params = append(params, newSlug)
		paramCount++
	}

	if updateData.Content != nil && *updateData.Content != "" {
		if len(*updateData.Content) < 10 {
			respondError(w, "Content must be at least 10 characters", http.StatusBadRequest)
			return
		}
		query += "content = $" + strconv.Itoa(paramCount) + ", "
		params = append(params, *updateData.Content)
		paramCount++
	}

	if updateData.Tags != nil {
		query += "tags = $" + strconv.Itoa(paramCount) + ", "
		params = append(params, pq.Array(updateData.Tags))
		paramCount++
	}

	if len(params) == 0 {
		respondError(w, "No fields to update", http.StatusBadRequest)
		return
	}

	query += "updated_at = NOW() WHERE id = $" + strconv.Itoa(paramCount)
	params = append(params, thread.ID)

	_, err = h.DB.Exec(query, params...)
	if err != nil {
		respondError(w, "Error updating thread: "+err.Error(), http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"message":        "Thread updated successfully",
		"updated_fields": len(params) - 1,
	})
}

// DeleteThread - Delete thread (author or moderator)
func (h *ForumHandler) DeleteThread(w http.ResponseWriter, r *http.Request) {
	userID := r.Context().Value("user_id").(uuid.UUID)
	vars := mux.Vars(r)
	threadSlug := vars["slug"]

	// Get thread
	var thread struct {
		ID         uuid.UUID `json:"id"`
		AuthorID   uuid.UUID `json:"author_id"`
		CategoryID uuid.UUID `json:"category_id"`
	}

	err := h.DB.QueryRow(`
        SELECT id, author_id, category_id
        FROM threads WHERE slug = $1
    `, threadSlug).Scan(&thread.ID, &thread.AuthorID, &thread.CategoryID)

	if err == sql.ErrNoRows {
		respondError(w, "Thread not found", http.StatusNotFound)
		return
	}

	// Check permissions
	if thread.AuthorID != userID {
		// Check if user has moderation permissions
		var canModerate bool
		h.DB.QueryRow(`
            SELECT EXISTS(
                SELECT 1 FROM user_discord_roles udr
                JOIN discord_roles dr ON udr.role_id = dr.id
                JOIN role_permissions rp ON dr.id = rp.role_id
                JOIN permissions p ON rp.permission_id = p.id
                WHERE udr.user_id = $1 AND p.code = 'mod.delete_any' AND rp.is_granted = true
            )
        `, userID).Scan(&canModerate)

		if !canModerate {
			respondError(w, "Not authorized to delete this thread", http.StatusForbidden)
			return
		}
	}

	// Start transaction
	tx, err := h.DB.Begin()
	if err != nil {
		respondError(w, "Error starting transaction", http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	// Soft delete (mark as hidden)
	_, err = tx.Exec("UPDATE threads SET is_hidden = true, updated_at = NOW() WHERE id = $1", thread.ID)
	if err != nil {
		respondError(w, "Error deleting thread", http.StatusInternalServerError)
		return
	}

	// Update category thread count
	_, err = tx.Exec("UPDATE categories SET thread_count = thread_count - 1 WHERE id = $1", thread.CategoryID)
	if err != nil {
		respondError(w, "Error updating category", http.StatusInternalServerError)
		return
	}

	// Update user post count
	_, err = tx.Exec("UPDATE users SET total_posts = total_posts - 1 WHERE id = $1", thread.AuthorID)
	// Ignore error

	if err := tx.Commit(); err != nil {
		respondError(w, "Error committing transaction", http.StatusInternalServerError)
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"message": "Thread deleted successfully",
	})
}

// ============================
// HELPER FUNCTIONS
// ============================

func generateSlug(title string) string {
	// Simple slug generation
	slug := strings.ToLower(title)
	slug = strings.ReplaceAll(slug, " ", "-")
	slug = strings.ReplaceAll(slug, "'", "")
	slug = strings.ReplaceAll(slug, "\"", "")

	// Remove non-alphanumeric except dashes
	var result strings.Builder
	for _, ch := range slug {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' {
			result.WriteRune(ch)
		}
	}

	slug = result.String()

	// Limit length
	if len(slug) > 100 {
		slug = slug[:100]
	}

	return slug
}

func timeSince(t time.Time) string {
	duration := time.Since(t)

	if duration < time.Minute {
		return "just now"
	} else if duration < time.Hour {
		minutes := int(duration.Minutes())
		return fmt.Sprintf("%d minute%s ago", minutes, pluralize(minutes))
	} else if duration < 24*time.Hour {
		hours := int(duration.Hours())
		return fmt.Sprintf("%d hour%s ago", hours, pluralize(hours))
	} else if duration < 30*24*time.Hour {
		days := int(duration.Hours() / 24)
		return fmt.Sprintf("%d day%s ago", days, pluralize(days))
	} else if duration < 365*24*time.Hour {
		months := int(duration.Hours() / (24 * 30))
		return fmt.Sprintf("%d month%s ago", months, pluralize(months))
	} else {
		years := int(duration.Hours() / (24 * 365))
		return fmt.Sprintf("%d year%s ago", years, pluralize(years))
	}
}

type UserPerm struct {
	Priority int
	IsStaff  bool
}

func GetUserPerm(db *sql.DB, userID uuid.UUID) (UserPerm, error) {
	var p UserPerm

	// is_staff_member (da tabela users)
	if err := db.QueryRow(`SELECT COALESCE(is_staff_member,false) FROM users WHERE id=$1`, userID).
		Scan(&p.IsStaff); err != nil {
		return p, err
	}

	// maior priority (da role staff)
	// Se quiser considerar roles não-staff também, remove AND dr.is_staff=true
	_ = db.QueryRow(`
		SELECT COALESCE(MAX(dr.priority), 0)
		FROM user_discord_roles udr
		JOIN discord_roles dr ON dr.id = udr.role_id
		WHERE udr.user_id = $1
	`, userID).Scan(&p.Priority)

	return p, nil
}
