package middleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestRequestLoggerOmitsURLCredentials(t *testing.T) {
	const secret = "synthetic-credential"
	for _, tt := range []struct {
		target string
		path   string
	}{
		{"/account/forgot-password/" + secret, "/account/forgot-password/[redacted]"},
		{"/ACCOUNT/%66orgot-password/" + secret + "?next=" + secret, "/account/forgot-password/[redacted]"},
		{"/account/./forgot-password/" + secret, "/account/forgot-password/[redacted]"},
		{"/account/confirm/" + secret, "/account/confirm/[redacted]"},
		{"/app/organizations/accept/" + secret, "/app/organizations/accept/[redacted]"},
		{"/app/organizations/reject/" + secret, "/app/organizations/reject/[redacted]"},
		{"/api/auth/invitations/" + secret + "/accept", "/api/auth/invitations/[redacted]"},
		{"/api/auth/verify-email?token=" + secret, "/api/auth/verify-email"},
		{"/auth/callback?code=" + secret + "&state=" + secret, "/auth/callback"},
		{"/account/forgot-password", "/account/forgot-password"},
		{"/assets/app.js?v=1", "/assets/app.js"},
	} {
		t.Run(tt.target, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })

			checkRequest := func(w http.ResponseWriter, r *http.Request) {
				if r.RequestURI != tt.target || r.URL.RequestURI() != tt.target {
					t.Errorf("handler received a modified request: %q (%q)", r.RequestURI, r.URL.RequestURI())
				}
				w.WriteHeader(http.StatusNoContent)
			}

			router := chi.NewRouter()
			router.Use(RequestLogger)
			router.Get("/api/auth/verify-email", checkRequest)
			router.Get("/api/auth/invitations/{id}/accept", checkRequest)
			router.NotFound(checkRequest)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.target, nil))
			if response.Code != http.StatusNoContent {
				t.Fatalf("got HTTP status %d", response.Code)
			}
			if strings.Contains(logs.String(), secret) {
				t.Fatal("credential appeared in the request log")
			}
			var entry struct {
				Method string `json:"method"`
				Path   string `json:"path"`
				Status int    `json:"status"`
			}
			if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
				t.Fatal(err)
			}
			if entry.Method != http.MethodGet || entry.Path != tt.path || entry.Status != http.StatusNoContent {
				t.Errorf("unexpected log entry: %+v", entry)
			}
		})
	}
}
