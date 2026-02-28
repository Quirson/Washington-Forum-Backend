package middleware

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"net/http"
)

type captureWriter struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (w *captureWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *captureWriter) Write(b []byte) (int, error) {
	w.buf.Write(b)
	return w.ResponseWriter.Write(b)
}

// PublicCache: cache para rotas públicas GET/HEAD
func PublicCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}

		cw := &captureWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(cw, r)

		// Só cacheia respostas OK
		if cw.status != http.StatusOK {
			return
		}

		// ETag baseado no body
		sum := sha1.Sum(cw.buf.Bytes())
		etag := `"` + hex.EncodeToString(sum[:]) + `"`

		// If-None-Match => 304
		if inm := r.Header.Get("If-None-Match"); inm != "" && inm == etag {
			w.Header().Set("ETag", etag)
			w.WriteHeader(http.StatusNotModified)
			return
		}

		// Cache forte: browser + edge
		w.Header().Set("ETag", etag)

		// 60s no browser, 10 min no edge, permite stale enquanto revalida
		w.Header().Set("Cache-Control", "public, max-age=60, s-maxage=600, stale-while-revalidate=86400, stale-if-error=86400")

		// Ajuda o Cloudflare a não misturar variações
		w.Header().Set("Vary", "Accept-Encoding")
	})
}
