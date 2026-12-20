package middleware

import (
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
)

// RequestLogger records the response without logging URL credentials.
func RequestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		logPath := requestLogPath(r)
		ww := chimiddleware.NewWrapResponseWriter(w, r.ProtoMajor)
		defer func() {
			slog.InfoContext(r.Context(), "HTTP request",
				"method", r.Method, "path", logPath, "remote_addr", r.RemoteAddr,
				"status", ww.Status(), "bytes", ww.BytesWritten(), "duration", time.Since(start))
		}()

		next.ServeHTTP(ww, r)
	})
}

func requestLogPath(r *http.Request) string {
	// Match the decoded path (including case variants accepted by Vue Router)
	// and the cleaned path used by the embedded frontend.
	decoded := strings.ToLower(r.URL.Path)
	cleaned := path.Clean(decoded)
	for _, prefix := range [...]string{
		"/account/forgot-password/",
		"/account/confirm/",
		"/app/organizations/accept/",
		"/app/organizations/reject/",
		"/api/auth/invitations/",
	} {
		if strings.HasPrefix(decoded, prefix) || strings.HasPrefix(cleaned, prefix) {
			return prefix + "[redacted]"
		}
	}

	// Never log the query: it can contain OAuth codes and verification tokens.
	return r.URL.EscapedPath()
}
