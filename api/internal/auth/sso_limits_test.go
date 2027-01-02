package auth

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFetchUserInfoLimitsProviderResponses(t *testing.T) {
	for _, oversizedPath := range []string{"/.well-known/openid-configuration", "/userinfo"} {
		t.Run(oversizedPath, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				doc := map[string]string{"userinfo_endpoint": "http://" + r.Host + "/userinfo"}
				if r.URL.Path == oversizedPath {
					doc["padding"] = strings.Repeat("x", 1<<20)
				}
				_ = json.NewEncoder(w).Encode(doc)
			}))
			t.Cleanup(server.Close)
			_, err := (&AuthHandler{}).fetchUserInfo(t.Context(), "token", server.URL)
			require.ErrorIs(t, err, io.ErrUnexpectedEOF)
		})
	}
}
