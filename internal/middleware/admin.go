package middleware

import (
	"context"
	"net/http"
)

func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := r.Context().Value("user_id")
		if userID == nil {
			http.Error(w, `{"success": false, "error": "Authentication required"}`, http.StatusUnauthorized)
			return
		}

		// TODO: Implementar verificação de admin
		// Por enquanto, permitir todos os usuários autenticados
		// Depois você implementa baseado nas roles do Discord

		ctx := context.WithValue(r.Context(), "is_admin", true)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
