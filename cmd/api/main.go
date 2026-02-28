package main

import (
	"context"
	"encoding/json"
	"fmt"
	"forum-backend/pkg/discord"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"forum-backend/internal/handlers"

	"forum-backend/internal/middleware"

	"forum-backend/internal/websocket"

	"forum-backend/pkg/database"

	"github.com/gorilla/mux"

	"github.com/joho/godotenv"

	"golang.org/x/oauth2"
)

func main() {
	// Load environment
	if err := godotenv.Load(); err != nil {
		log.Println("⚠️  No .env file found, using environment variables")
	}

	// Connect to database
	if err := database.Init(); err != nil {
		log.Fatal("❌ Failed to connect to database:", err)
	}
	defer database.Close()

	log.Println("✅ Database connected successfully!")
	wsHub := websocket.GetHub()
	go wsHub.Run()

	// ===== INITIALIZE ALL HANDLERS =====
	authHandler := &handlers.AuthHandler{DB: database.DB}
	userHandler := &handlers.UserHandler{DB: database.DB}
	forumHandler := &handlers.ForumHandler{DB: database.DB}
	factionHandler := &handlers.FactionHandler{DB: database.DB}
	applicationHandler := &handlers.ApplicationHandler{DB: database.DB}
	mediaHandler := handlers.NewMediaHandler(database.DB)
	notificationHandler := &handlers.NotificationHandler{DB: database.DB}
	announcementHandler := &handlers.AnnouncementHandler{DB: database.DB}
	postsHandler := &handlers.PostsHandler{DB: database.DB}
	postCommentsHandler := handlers.NewPostCommentsHandler(database.DB)
	communityContentHandler := &handlers.CommunityContentHandler{DB: database.DB}
	homeNewsHandler := &handlers.HomeNewsHandler{DB: database.DB}
	homeUpdatesHandler := &handlers.HomeUpdatesHandler{DB: database.DB}

	messagesHandler := &handlers.MessagesHandler{
		DB:  database.DB,
		Hub: wsHub,
	}
	// Adicione este handler após os outros handlers
	activityHandler := &handlers.ActivityHandler{DB: database.DB}
	managementHandler := &handlers.ManagementHandler{DB: database.DB}
	metaHandler := handlers.NewMetaHandler()
	// ===== DISCORD OAUTH CONFIGURATION =====
	discordConfig := &oauth2.Config{
		ClientID:     os.Getenv("DISCORD_CLIENT_ID"),
		ClientSecret: os.Getenv("DISCORD_CLIENT_SECRET"),
		RedirectURL:  os.Getenv("DISCORD_REDIRECT_URL"),
		Scopes:       []string{"identify", "email", "guilds", "guilds.members.read"},
		Endpoint:     discord.Endpoint,
	}

	discordHandler := &handlers.DiscordHandler{
		DB:          database.DB,
		OAuthConfig: discordConfig,
	}

	// Log Discord config status
	if discordConfig.ClientID != "" && discordConfig.ClientSecret != "" && discordConfig.ClientID != "YOUR_DISCORD_CLIENT_ID_HERE" {
		log.Println("✅ Discord OAuth configured")
		log.Printf("   Client ID: %s", discordConfig.ClientID)
		log.Printf("   Redirect URL: %s", discordConfig.RedirectURL)
	} else {
		log.Println("⚠️  Discord OAuth not configured or using placeholder values")
		log.Println("   Please set DISCORD_CLIENT_ID and DISCORD_CLIENT_SECRET in .env")
		log.Println("   Go to: https://discord.com/developers/applications")
	}

	// ===== CREATE ROUTER =====
	router := mux.NewRouter()
	router.Use(middleware.GlobalPublicCache)

	// ===== CORS MIDDLEWARE CORRIGIDO =====
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

			// WebSocket upgrade
			if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
				w.Header().Set("Access-Control-Allow-Origin", "*")
				next.ServeHTTP(w, r)
				return
			}

			origin := r.Header.Get("Origin")

			allowed := map[string]bool{
				"https://forum.washingtongaming.tech": true,
				"http://forum.washingtongaming.tech":  true,
				"https://washingtongaming.tech":       true,
				"http://127.0.0.1:5173":               true,
				"http://0.0.0.0:5173":                 true,
				"http://localhost:5175":               true,
				"http://localhost:3000":               true,
			}

			if origin != "" && allowed[origin] {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Credentials", "true")
			}

			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With, Accept, Origin")
			w.Header().Set("Access-Control-Expose-Headers", "Authorization")
			w.Header().Set("Access-Control-Max-Age", "86400")

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		})
	})

	// ===== HEALTH & STATUS =====
	startTime := time.Now()

	router.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		response := map[string]interface{}{
			"message":   "Washington Roleplay Community Forum",
			"version":   "1.0.0",
			"status":    "online",
			"timestamp": time.Now().Format(time.RFC3339),
			"features":  []string{"forum", "factions", "applications", "discord_sync", "notifications"},
			"endpoints": "/api/v1",
			"docs":      "Check /health for API status",
		}

		// Adicionar warning se Discord não estiver configurado
		if discordConfig.ClientID == "" || discordConfig.ClientID == "YOUR_DISCORD_CLIENT_ID_HERE" {
			response["warning"] = "Discord OAuth not configured"
		}

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(response)
	})

	router.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		// Verificar conexão com banco
		dbStatus := "connected"
		if err := database.DB.Ping(); err != nil {
			dbStatus = "disconnected"
		}

		response := map[string]interface{}{
			"status":      "healthy",
			"database":    dbStatus,
			"timestamp":   time.Now().Format(time.RFC3339),
			"uptime":      time.Since(startTime).String(),
			"environment": os.Getenv("APP_ENV"),
		}

		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(response)
	})

	// ===== API V1 ROUTES =====
	api := router.PathPrefix("/api/v1").Subrouter()
	bot := api.PathPrefix("/bot").Subrouter()
	bot.Use(middleware.BotAuthMiddleware)

	// ======================
	// FACTIONS (PUBLIC LIST)
	// ======================
	api.HandleFunc("/factions",
		factionHandler.GetFactions).Methods("GET", "OPTIONS")
	api.HandleFunc("/factions/{id}/applications",
		factionHandler.GetFactionApplications).Methods("GET", "OPTIONS")

	api.HandleFunc("/home/news",
		homeNewsHandler.List).Methods("GET", "OPTIONS")
	api.HandleFunc("/home/updates", homeUpdatesHandler.List).Methods("GET", "OPTIONS")

	// Posts (PUBLIC)
	api.Handle("/posts", middleware.PublicCache(http.HandlerFunc(postsHandler.ListPosts))).Methods("GET", "OPTIONS")
	api.HandleFunc("/posts/{id}/comments",
		postsHandler.ListComments).Methods("GET", "OPTIONS")

	api.HandleFunc("/home/content",
		communityContentHandler.List).Methods("GET", "OPTIONS")

	// ===== PUBLIC ROUTES =====
	api.HandleFunc("/meta/sa-locations",
		metaHandler.GetSALocations).Methods("GET", "OPTIONS")

	// Auth
	api.HandleFunc("/auth/register",
		authHandler.Register).Methods("POST", "OPTIONS")
	api.HandleFunc("/auth/login",
		authHandler.Login).Methods("POST", "OPTIONS")
	api.HandleFunc("/auth/verify-email",
		authHandler.VerifyEmail).Methods("GET", "OPTIONS")
	api.HandleFunc("/auth/resend-verification",
		authHandler.ResendVerificationEmail).Methods("POST", "OPTIONS")
	// Após linha ~95 (rotas públicas de auth):
	api.HandleFunc("/auth/logout",
		authHandler.Logout).Methods("POST", "OPTIONS")
	api.HandleFunc("/auth/forgot-password",
		authHandler.ForgotPassword).Methods("POST", "OPTIONS")
	api.HandleFunc("/auth/reset-password",
		authHandler.ResetPassword).Methods("POST", "OPTIONS")

	// Users
	api.HandleFunc("/users",
		userHandler.ListUsers).Methods("GET", "OPTIONS")
	api.HandleFunc("/users/{id}",
		userHandler.GetUserProfile).Methods("GET", "OPTIONS")
	api.HandleFunc("/users/{id}/followers",
		userHandler.GetFollowers).Methods("GET", "OPTIONS")
	api.HandleFunc("/users/{id}/following",
		userHandler.GetFollowing).Methods("GET", "OPTIONS")
	api.HandleFunc("/users/{id}/stats",
		userHandler.GetUserStats).Methods("GET", "OPTIONS")
	api.HandleFunc("/users/{id}/threads",
		userHandler.GetUserThreads).Methods("GET", "OPTIONS")
	api.HandleFunc("/users/{id}/roles",
		userHandler.GetUserRoles).Methods("GET", "OPTIONS")
	api.HandleFunc("/users/search",
		userHandler.SearchUsers).Methods("GET", "OPTIONS")

	// mensagens
	wsRouter := api.PathPrefix("/ws").Subrouter()
	wsRouter.Use(middleware.WebSocketAuthMiddleware) // Usar o novo middleware
	wsRouter.HandleFunc("/messages", messagesHandler.HandleWebSocket).Methods("GET", "OPTIONS")

	// Forum
	api.HandleFunc("/forum/categories",
		forumHandler.GetCategories).Methods("GET", "OPTIONS")
	api.HandleFunc("/forum/categories/{slug}",
		forumHandler.GetCategory).Methods("GET", "OPTIONS")
	api.HandleFunc("/forum/threads/{slug}",
		forumHandler.GetThread).Methods("GET", "OPTIONS")

	// Adicionar esta rota que está faltando (forum stats)
	api.HandleFunc("/forum/stats", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		response := map[string]interface{}{
			"success": true,
			"stats": map[string]interface{}{
				"total_threads": 0,
				"total_posts":   0,
				"total_users":   0,
				"online_users":  0,
			},
			"message": "Forum statistics endpoint",
		}
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(response)
	}).Methods("GET", "OPTIONS")

	// Announcements
	api.HandleFunc("/announcements", announcementHandler.GetAnnouncements).Methods("GET", "OPTIONS")

	// Applications
	// Applications (public)
	api.HandleFunc("/applications/templates",
		applicationHandler.GetFormTemplates).Methods("GET", "OPTIONS")
	api.HandleFunc("/applications/public/{code}/submissions",
		applicationHandler.GetPublicTemplateSubmissions).Methods("GET", "OPTIONS")
	api.HandleFunc("/applications/public/submissions/{id}",
		applicationHandler.GetPublicSubmission).Methods("GET", "OPTIONS")

	// Discord OAuth
	api.HandleFunc("/discord/connect", discordHandler.ConnectDiscord).Methods("GET", "OPTIONS")
	api.HandleFunc("/discord/callback", discordHandler.DiscordCallback).Methods("GET", "OPTIONS")

	// Media (Static files)
	fs := http.FileServer(http.Dir("uploads"))
	router.PathPrefix("/uploads/").Handler(http.StripPrefix("/uploads/", fs))

	// ===== PROTECTED ROUTES =====
	protected := api.PathPrefix("").Subrouter()
	protected.Use(middleware.AuthMiddleware)

	// Auth
	protected.HandleFunc("/auth/me", authHandler.GetCurrentUser).Methods("GET", "OPTIONS")
	protected.HandleFunc("/auth/me", authHandler.UpdateProfile).Methods("PUT", "OPTIONS")
	protected.HandleFunc("/auth/logout", authHandler.Logout).Methods("POST", "OPTIONS")
	protected.HandleFunc("/auth/change-password", authHandler.ChangePassword).Methods("PUT", "OPTIONS")

	// Users
	protected.HandleFunc("/users/me", userHandler.UpdateProfile).Methods("PUT", "OPTIONS")
	protected.HandleFunc("/users/me/password", userHandler.ChangePassword).Methods("PUT", "OPTIONS")
	protected.HandleFunc("/users/{id}/follow", userHandler.FollowUser).Methods("POST", "OPTIONS")
	protected.HandleFunc("/users/{id}/follow", userHandler.UnfollowUser).Methods("DELETE", "OPTIONS")

	protected.HandleFunc("/messages", messagesHandler.GetConversations).Methods("GET", "OPTIONS")
	protected.HandleFunc("/messages/{id}", messagesHandler.GetMessages).Methods("GET", "OPTIONS")
	protected.HandleFunc("/messages/send", messagesHandler.SendMessage).Methods("POST", "OPTIONS")
	protected.HandleFunc("/messages/check/{user_id}", messagesHandler.CheckConversation).Methods("GET", "OPTIONS")

	// Forum
	protected.HandleFunc("/forum/categories/{slug}/threads", forumHandler.CreateThread).Methods("POST", "OPTIONS")
	protected.HandleFunc("/forum/threads/{slug}/replies", forumHandler.CreateReply).Methods("POST", "OPTIONS")
	protected.HandleFunc("/forum/threads/{slug}/like", forumHandler.LikeThread).Methods("POST", "OPTIONS")
	protected.HandleFunc("/forum/threads/{slug}/subscribe", forumHandler.SubscribeThread).Methods("POST", "OPTIONS")
	protected.HandleFunc("/forum/threads/{slug}", forumHandler.UpdateThread).Methods("PUT", "OPTIONS")
	protected.HandleFunc("/forum/threads/{slug}", forumHandler.DeleteThread).Methods("DELETE", "OPTIONS")
	protected.HandleFunc("/media/upload/base64", mediaHandler.UploadBase64Image).Methods("POST", "OPTIONS")
	protected.HandleFunc("/media", mediaHandler.GetUserMedia).Methods("GET", "OPTIONS")
	protected.HandleFunc("/media/{id}", mediaHandler.DeleteMedia).Methods("DELETE", "OPTIONS")

	protected.HandleFunc("/home/content", communityContentHandler.Create).Methods("POST", "OPTIONS")
	protected.HandleFunc("/home/content/{id}", communityContentHandler.Delete).Methods("DELETE", "OPTIONS")
	// MANAGEMENT OF THE FORUM
	// ===== MANAGEMENT (PAINEL STAFF) =====
	management := protected.PathPrefix("/management").Subrouter()

	allowed := map[string]bool{
		"Founder":                 true,
		"Server Manager":          true,
		"Management Team":         true,
		"Head of Staff":           true,
		"Assistant head of Staff": true,
		"Supervisor":              true,
		"Senior Administrator":    true,
		"Administrator":           true,
		"Moderator":               true,
		"Ticket Manager":          true,
		"Faction Organizer":       true,
		"WCRP | Developer":        true,
	}
	management.Use(handlers.RequireManagementRole(database.DB, 600, allowed))

	// main.go - ordem importa no gorilla/mux
	management.HandleFunc("/users/{id}/roles", managementHandler.GetUserRoles).Methods("GET", "OPTIONS")
	management.HandleFunc("/users/{id}/roles", managementHandler.PatchUserRoles).Methods("PATCH", "OPTIONS")
	management.HandleFunc("/users/{id}/ban", managementHandler.BanUser).Methods("PATCH", "OPTIONS")
	management.HandleFunc("/users/{id}/unban", managementHandler.UnbanUser).Methods("PATCH", "OPTIONS")
	management.HandleFunc("/users/{id}", managementHandler.DeleteUser).Methods("DELETE", "OPTIONS")
	management.HandleFunc("/users", managementHandler.ListUsersForManagement).Methods("GET", "OPTIONS")
	management.HandleFunc("/roles", managementHandler.GetAllRoles).Methods("GET", "OPTIONS")

	protected.HandleFunc("/home/news", homeNewsHandler.Create).Methods("POST", "OPTIONS")
	protected.HandleFunc("/home/news/{id}", homeNewsHandler.Delete).Methods("DELETE", "OPTIONS")

	protected.HandleFunc("/home/updates", homeUpdatesHandler.Create).Methods("POST", "OPTIONS")
	protected.HandleFunc("/home/updates/{id}", homeUpdatesHandler.Delete).Methods("DELETE", "OPTIONS")

	// Adicionar esta rota que está sendo chamada
	api.HandleFunc("/forum/threads", func(w http.ResponseWriter, r *http.Request) {
		// Esta função deve ser implementada no forumHandler
		// Por enquanto, retornar uma resposta básica
		w.Header().Set("Content-Type", "application/json")
		response := map[string]interface{}{
			"success": true,
			"threads": []interface{}{},
			"message": "Latest threads endpoint - implement in forumHandler",
		}
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(response)
	}).Methods("GET", "OPTIONS")
	// NO main.go, substitua a função /staff-test por esta VERSÃO CORRIGIDA:
	api.HandleFunc("/staff", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		// Query COMPLETA que pega TUDO
		rows, err := database.DB.Query(`
				SELECT *
				FROM (
					SELECT DISTINCT ON (u.id)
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
						dr.display_name as highest_role,
						dr.color as role_color,
						dr.priority as role_priority
					FROM users u
				
					-- 🔥 AGORA OBRIGA TER ROLE STAFF
					INNER JOIN user_discord_roles udr 
						ON u.id = udr.user_id
				
					INNER JOIN discord_roles dr 
						ON udr.role_id = dr.id
						AND dr.is_staff = true
				
					WHERE 
						u.is_staff_member = true
						AND u.is_banned = false
				
					ORDER BY u.id, dr.priority DESC
				) s
				ORDER BY s.role_priority DESC, s.username;
		`)

		if err != nil {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   err.Error(),
			})
			return
		}
		defer rows.Close()

		var staff []map[string]interface{}
		for rows.Next() {
			var (
				id, username, avatarURL, discordAvatar, sampName, sampFaction, sampRank string
				totalPosts, totalLikes, totalFollowers                                  int
				joinDate, lastSeen                                                      time.Time
				highestRole, roleColor                                                  string
				rolePriority                                                            int
			)

			err := rows.Scan(
				&id, &username, &avatarURL, &discordAvatar,
				&sampName, &sampFaction, &sampRank,
				&totalPosts, &totalLikes, &totalFollowers,
				&joinDate, &lastSeen,
				&highestRole, &roleColor, &rolePriority,
			)
			if err != nil {
				continue
			}

			isOnline := time.Since(lastSeen) < 5*time.Minute

			// Avatar inteligente
			finalAvatarURL := avatarURL
			if finalAvatarURL == "" && discordAvatar != "" {
				finalAvatarURL = fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.png", id, discordAvatar)
			}
			if finalAvatarURL == "" {
				colorHex := strings.TrimPrefix(roleColor, "#")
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
				"highest_role":    highestRole,
				"role_color":      roleColor,
				"role_priority":   rolePriority,
				"is_staff_member": true,
			})
		}

		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": true,
			"count":   len(staff),
			"staff":   staff,
		})
	}).Methods("GET", "OPTIONS")

	// Factions
	// THREADS (FACTIONS)
	protected.HandleFunc(
		"/factions/{id}/threads",
		handlers.RequireFactionPermission(factionHandler, "view", factionHandler.ListFactionThreads),
	).Methods("GET", "OPTIONS")

	protected.HandleFunc(
		"/factions/{id}/threads",
		handlers.RequireFactionPermission(factionHandler, "manage_members", factionHandler.CreateFactionThread),
	).Methods("POST", "OPTIONS")

	protected.HandleFunc(
		"/factions/{id}/threads/{slug}",
		handlers.RequireFactionPermission(factionHandler, "view_threads", factionHandler.GetFactionThread),
	).Methods("GET", "OPTIONS")

	protected.HandleFunc(
		"/factions/{id}/threads/{slug}/replies",
		handlers.RequireFactionPermission(factionHandler, "view_threads", factionHandler.CreateFactionReply),
	).Methods("POST", "OPTIONS")
	// VIEW
	protected.HandleFunc(
		"/factions/{id}",
		handlers.RequireFactionPermission(factionHandler, "view", factionHandler.GetFaction),
	).Methods("GET", "OPTIONS")

	// MESSAGES (chat apenas membros)
	protected.HandleFunc(
		"/factions/{id}/messages",
		handlers.RequireFactionPermission(factionHandler, "chat", factionHandler.GetFactionMessages),
	).Methods("GET", "OPTIONS")

	protected.HandleFunc(
		"/factions/{id}/messages",
		handlers.RequireFactionPermission(factionHandler, "chat", factionHandler.SendFactionMessage),
	).Methods("POST", "OPTIONS")

	// REVIEW APPLICATIONS (precisa permissão especial)
	protected.HandleFunc(
		"/factions/{id}/applications/{appId}/review",
		handlers.RequireFactionPermission(factionHandler, "review_applications", factionHandler.ReviewFactionApplication),
	).Methods("PATCH", "OPTIONS")

	// MEMBERS
	protected.HandleFunc(
		"/factions/{id}/members",
		handlers.RequireFactionPermission(factionHandler, "manage_members", factionHandler.AddFactionMember),
	).Methods("POST", "OPTIONS")

	protected.HandleFunc(
		"/factions/{id}/members/{user_id}",
		handlers.RequireFactionPermission(factionHandler, "manage_members", factionHandler.RemoveFactionMember),
	).Methods("DELETE", "OPTIONS")

	// SET LEADER
	protected.HandleFunc(
		"/factions/{id}/leader",
		handlers.RequireFactionPermission(factionHandler, "set_leader", factionHandler.SetFactionLeader),
	).Methods("PUT", "OPTIONS")

	protected.HandleFunc(
		"/factions/{id}/messages",
		handlers.RequireFactionPermission(factionHandler, "view", factionHandler.SendFactionMessage),
	).Methods("POST", "OPTIONS")

	protected.HandleFunc(
		"/factions/{id}/applications/me",
		handlers.RequireFactionPermission(factionHandler, "view", factionHandler.GetMyFactionApplication),
	).Methods("GET", "OPTIONS")
	protected.HandleFunc("/factions/{id}/applications", factionHandler.SubmitFactionApplication).Methods("POST", "OPTIONS")
	// Activity (applications)
	api.HandleFunc("/activity/applications", activityHandler.GetFactionApplicationActivity).Methods("GET", "OPTIONS")
	api.HandleFunc("/activity", activityHandler.GetFactionApplicationActivity).Methods("GET", "OPTIONS")

	// Applications
	protected.HandleFunc("/applications/{code}/submit", applicationHandler.SubmitForm).Methods("POST", "OPTIONS")

	protected.HandleFunc("/applications/reviews/pending",
		applicationHandler.GetPendingReviews).Methods("GET", "OPTIONS")
	protected.HandleFunc("/applications/{code}/submit", applicationHandler.SubmitForm).Methods("POST", "OPTIONS")
	protected.HandleFunc("/applications/submissions/{id}", applicationHandler.GetSubmission).Methods("GET", "OPTIONS")
	protected.HandleFunc("/applications/reviews/pending", applicationHandler.GetPendingReviews).Methods("GET", "OPTIONS")
	protected.HandleFunc("/applications/submissions/{id}/review", applicationHandler.ReviewSubmission).Methods("POST", "OPTIONS")
	protected.HandleFunc("/applications/submissions", applicationHandler.ListMySubmissions).Methods("GET", "OPTIONS")

	// Media
	protected.HandleFunc("/media/upload", mediaHandler.UploadImage).Methods("POST", "OPTIONS")
	protected.HandleFunc("/media", mediaHandler.GetUserMedia).Methods("GET", "OPTIONS")
	protected.HandleFunc("/media/{id}", mediaHandler.DeleteMedia).Methods("DELETE", "OPTIONS")

	// Notifications
	protected.HandleFunc("/notifications", notificationHandler.GetNotifications).Methods("GET", "OPTIONS")
	protected.HandleFunc("/notifications/{id}/read", notificationHandler.MarkAsRead).Methods("PUT", "OPTIONS")
	protected.HandleFunc("/notifications/read-all", notificationHandler.MarkAllAsRead).Methods("PUT", "OPTIONS")
	protected.HandleFunc("/notifications/{id}", notificationHandler.DeleteNotification).Methods("DELETE", "OPTIONS")

	// Discord
	protected.HandleFunc("/discord/status", discordHandler.GetDiscordStatus).Methods("GET", "OPTIONS")
	protected.HandleFunc("/discord/sync", discordHandler.SyncDiscordRoles).Methods("POST", "OPTIONS")
	protected.HandleFunc("/discord/disconnect", discordHandler.DisconnectDiscord).Methods("DELETE", "OPTIONS")

	// Announcements
	protected.HandleFunc("/announcements", announcementHandler.CreateAnnouncement).Methods("POST", "OPTIONS")

	// Posts
	// Posts (PROTECTED)
	protected.HandleFunc("/posts", postsHandler.CreatePost).Methods("POST", "OPTIONS")
	protected.HandleFunc("/posts/{id}", postsHandler.DeletePost).Methods("DELETE", "OPTIONS")
	protected.HandleFunc("/posts/{id}/like", postsHandler.LikePost).Methods("POST", "OPTIONS")
	protected.HandleFunc("/posts/{id}/like", postsHandler.UnlikePost).Methods("DELETE", "OPTIONS")
	protected.HandleFunc("/posts/{id}/comments", postsHandler.CreateComment).Methods("POST", "OPTIONS")
	protected.HandleFunc("/posts/{id}/comments/{commentId}", postsHandler.DeleteComment).Methods("DELETE", "OPTIONS")
	protected.HandleFunc("/posts/{id}/hide", postsHandler.HidePost).Methods("PATCH", "OPTIONS")
	protected.HandleFunc("/posts/{id}/comments", postCommentsHandler.ListComments).Methods("GET", "OPTIONS")
	protected.HandleFunc("/posts/{id}/comments", postCommentsHandler.CreateComment).Methods("POST", "OPTIONS")

	// ===== SERVER CONFIG =====
	port := os.Getenv("APP_PORT")
	if port == "" {
		port = "8080"
	}

	server := &http.Server{
		Addr:         ":" + port,
		Handler:      router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// ===== GRACEFUL SHUTDOWN =====
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	// Start server
	go func() {
		log.Printf("🚀 Server starting on http://localhost:%s", port)
		log.Printf("📊 Health: http://localhost:%s/health", port)
		log.Printf("🔧 API: http://localhost:%s/api/v1", port)

		// Mostrar warning se Discord não estiver configurado
		if discordConfig.ClientID == "" || strings.Contains(discordConfig.ClientID, "YOUR_DISCORD") {
			log.Println("")
			log.Println("⚠️  WARNING: Discord OAuth not configured")
			log.Println("   Set DISCORD_CLIENT_ID and DISCORD_CLIENT_SECRET in .env")
			log.Println("   Discord login will NOT work until configured")
		} else {
			log.Printf("🎮 Discord: http://localhost:%s/api/v1/discord/connect", port)
		}

		log.Println("")
		log.Println("✅ BACKEND READY FOR FRONTEND!")
		log.Println("📋 CORS configured for: http://localhost:3000")

		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("❌ Server error: %v", err)
		}
		host := strings.TrimSpace(os.Getenv("SMTP_HOST"))
		portStr := strings.TrimSpace(os.Getenv("SMTP_PORT"))
		user := strings.TrimSpace(os.Getenv("SMTP_USER"))
		from := strings.TrimSpace(os.Getenv("MAIL_FROM"))

		log.Println("SMTP_HOST:", host)
		log.Println("SMTP_PORT:", portStr)
		log.Println("SMTP_USER:", user)
		log.Println("MAIL_FROM:", from)
	}()

	// Wait for shutdown signal
	<-stop
	log.Println("🛑 Shutting down server...")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Printf("⚠️ Server shutdown error: %v", err)
	}

	log.Println("✅ Server stopped gracefully")
}
