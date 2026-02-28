package middleware

import (
	"net/http"
	"strings"
)

// Rotas que NUNCA devem cachear
var noCachePrefixes = []string{
	"/api/v1/auth",
	"/api/v1/messages",
	"/api/v1/notifications",
	"/api/v1/management",
	"/api/v1/media/upload",
	"/api/v1/ws",
}

// verifica se rota é protegida
func shouldBypass(path string) bool {
	for _, p := range noCachePrefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

func GlobalPublicCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		// Só cache GET
		if r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}

		// Se tem token → NÃO cache
		if r.Header.Get("Authorization") != "" {
			w.Header().Set("Cache-Control", "private, no-store")
			next.ServeHTTP(w, r)
			return
		}

		// Rotas proibidas
		if shouldBypass(r.URL.Path) {
			w.Header().Set("Cache-Control", "private, no-store")
			next.ServeHTTP(w, r)
			return
		}

		// ✅ CACHE GLOBAL
		w.Header().Set(
			"Cache-Control",
			"public, max-age=30, s-maxage=60, stale-while-revalidate=30",
		)

		next.ServeHTTP(w, r)
	})
}
