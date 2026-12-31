package checker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runWebInstallerCheck(t *testing.T, handler http.HandlerFunc) Result {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	output := NewOutput(nil)
	checkWebInstaller(context.Background(), Input{URL: server.URL + "/", WebClient: server.Client()}, output)
	return output.Result()
}

func TestCheckWebInstaller_Exposed(t *testing.T) {
	result := runWebInstallerCheck(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shopware-installer.phar.php":
			http.Redirect(w, r, "/shopware-installer.phar.php/en/", http.StatusFound)
		case "/shopware-installer.phar.php/en/":
			_, _ = w.Write([]byte("<html>Shopware Installer</html>"))
		default:
			http.NotFound(w, r)
		}
	})

	require.Len(t, result.Checks, 1)
	assert.Equal(t, webInstallerCheckID, result.Checks[0].ID)
	assert.Equal(t, StatusRed, result.Checks[0].Level)
	assert.Equal(t, "check.installer.exposed", result.Checks[0].MessageKey)
	assert.Equal(t, SourceSecurity, result.Checks[0].Source)
	assert.Equal(t, StatusRed, result.Status)
}

func TestCheckWebInstaller_NotFound(t *testing.T) {
	result := runWebInstallerCheck(t, http.NotFound)

	require.Len(t, result.Checks, 1)
	assert.Equal(t, StatusGreen, result.Checks[0].Level)
	assert.Equal(t, "check.installer.notFound", result.Checks[0].MessageKey)
}

func TestCheckWebInstaller_RedirectAwayIsNotExposed(t *testing.T) {
	result := runWebInstallerCheck(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			_, _ = w.Write([]byte("storefront"))
			return
		}
		http.Redirect(w, r, "/", http.StatusMovedPermanently)
	})

	require.Len(t, result.Checks, 1)
	assert.Equal(t, StatusGreen, result.Checks[0].Level)
}

func TestCheckWebInstaller_ServerErrorIsUnavailable(t *testing.T) {
	result := runWebInstallerCheck(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	})

	assert.Empty(t, result.Checks)
	assert.Contains(t, result.Unavailable, UnavailableSource{Source: SourceSecurity, IDPrefix: prefixWebInstaller})
}

func TestCheckWebInstaller_SkipsWithoutClient(t *testing.T) {
	output := NewOutput(nil)
	checkWebInstaller(context.Background(), Input{URL: "https://shop.example"}, output)
	result := output.Result()
	assert.Empty(t, result.Checks)
	assert.Empty(t, result.Unavailable)
}
