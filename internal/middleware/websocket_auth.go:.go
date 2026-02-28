// internal/middleware/websocket_auth.go
package middleware

import (
	"context"
	"log"
	"net/http"
	"strings"

	"forum-backend/pkg/auth"
)

// WebSocketAuthMiddleware - Middleware específico para WebSocket
func WebSocketAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("🛡️ WebSocket Auth Middleware triggered for: %s", r.URL.Path)

		var token string
		token = r.URL.Query().Get("token")
		log.Printf("🔍 Token from query: %s", token)

		// Se não tiver na query, tentar no header
		if token == "" {
			authHeader := r.Header.Get("Authorization")
			log.Printf("🔍 Authorization header: %s", authHeader)
			if authHeader != "" {
				parts := strings.Split(authHeader, " ")
				if len(parts) == 2 && parts[0] == "Bearer" {
					token = parts[1]
					log.Printf("🔍 Token from header: %s", token)
				}
			}
		}

		if token == "" {
			log.Printf("❌ No token found!")
			http.Error(w, "Authentication required", http.StatusUnauthorized)
			return
		}

		claims, err := auth.ValidateToken(token)
		if err != nil {
			log.Printf("❌ Token validation error: %v", err)
			http.Error(w, "Invalid token", http.StatusUnauthorized)
			return
		}

		log.Printf("✅ Token valid for user: %s (ID: %s)", claims.Username, claims.UserID)

		ctx := context.WithValue(r.Context(), "user_id", claims.UserID)
		ctx = context.WithValue(ctx, "username", claims.Username)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
