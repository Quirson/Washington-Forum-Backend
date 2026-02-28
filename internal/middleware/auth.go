package middleware

import (
	"context"
	"net/http"
	"strings"

	"forum-backend/pkg/auth"
)

// AuthMiddleware - Suporta Bearer token e cookie
func AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var token string

		// Primeiro tentar Bearer token
		authHeader := r.Header.Get("Authorization")
		if authHeader != "" {
			parts := strings.Split(authHeader, " ")
			if len(parts) == 2 && parts[0] == "Bearer" {
				token = parts[1]
			}
		}

		// Se não tiver Bearer token, tentar cookie
		if token == "" {
			cookie, err := r.Cookie("forum_token")
			if err == nil && cookie.Value != "" {
				token = cookie.Value
			}
		}

		if token == "" {
			http.Error(w, `{"success": false, "error": "Authentication required"}`, http.StatusUnauthorized)
			return
		}

		claims, err := auth.ValidateToken(token)
		if err != nil {
			// Remover cookie inválido
			http.SetCookie(w, &http.Cookie{
				Name:     "forum_token",
				Value:    "",
				Path:     "/",
				MaxAge:   -1,
				HttpOnly: true,
			})

			http.Error(w, `{"success": false, "error": "Invalid token"}`, http.StatusUnauthorized)
			return
		}

		ctx := context.WithValue(r.Context(), "user_id", claims.UserID)
		ctx = context.WithValue(ctx, "username", claims.Username)
		ctx = context.WithValue(ctx, "email", claims.Email)
		ctx = context.WithValue(ctx, "roles", claims.Roles)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// OptionalAuth - Versão que não requer autenticação obrigatória
func OptionalAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var token string

		// Tentar Bearer token
		authHeader := r.Header.Get("Authorization")
		if authHeader != "" {
			parts := strings.Split(authHeader, " ")
			if len(parts) == 2 && parts[0] == "Bearer" {
				token = parts[1]
			}
		}

		// Tentar cookie
		if token == "" {
			cookie, err := r.Cookie("forum_token")
			if err == nil && cookie.Value != "" {
				token = cookie.Value
			}
		}

		if token != "" {
			claims, err := auth.ValidateToken(token)
			if err == nil {
				ctx := context.WithValue(r.Context(), "user_id", claims.UserID)
				ctx = context.WithValue(ctx, "username", claims.Username)
				ctx = context.WithValue(ctx, "email", claims.Email)
				ctx = context.WithValue(ctx, "roles", claims.Roles)
				r = r.WithContext(ctx)
			}
		}

		next.ServeHTTP(w, r)
	})
}
