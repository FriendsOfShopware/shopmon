package webui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testFS() fs.FS {
	return fstest.MapFS{
		"index.html":              {Data: []byte("<html>frontend</html>")},
		"assets/app.js":           {Data: []byte("console.log('ok')")},
		"assets/large.js":         {Data: []byte(strings.Repeat("console.log('ok');\n", 512))},
		"favicon.ico":             {Data: []byte("ico")},
		"site.webmanifest":        {Data: []byte("{}")},
		"nested/route/index.html": {Data: []byte("<html>nested</html>")},
	}
}

func TestNewHandlerServesIndexForSPARoutes(t *testing.T) {
	handler := NewHandler(testFS())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/app/dashboard", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)

	assert.Contains(t, rec.Body.String(), "frontend")
}

func TestNewHandlerServesIndexForSSOCallbackWithDomainProviderID(t *testing.T) {
	handler := NewHandler(testFS())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/sso/callback/sso-example.com?code=x&state=y", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "frontend")
}

func TestNewHandlerServesStaticAssets(t *testing.T) {
	handler := NewHandler(testFS())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/assets/app.js", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)

	assert.Contains(t, rec.Header().Get("Cache-Control"), "immutable")
}

func TestNewHandlerCompressesAssets(t *testing.T) {
	handler := NewHandler(testFS())

	for _, encoding := range []string{"zstd", "gzip"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/assets/large.js", nil)
		req.Header.Set("Accept-Encoding", encoding)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code, encoding)

		assert.Equal(t, encoding, rec.Header().Get("Content-Encoding"), encoding)

		assert.NotEmpty(t, rec.Header().Get("Cache-Control"), "%s: expected cache headers to survive compression", encoding)
	}
}

func TestNewHandlerSkipsTinyAssets(t *testing.T) {
	handler := NewHandler(testFS())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/assets/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip, zstd")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// app.js is below MinSize, so it must be served uncompressed.
	assert.Empty(t, rec.Header().Get("Content-Encoding"), "expected no Content-Encoding for tiny asset")
}

func TestNewHandlerDoesNotHijackAPIOrMissingAssets(t *testing.T) {
	handler := NewHandler(testFS())

	for _, requestPath := range []string{"/api/health", "/assets/missing.js"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, requestPath, nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code, requestPath)
	}
}

func TestNewHandlerSetsContentSecurityPolicy(t *testing.T) {
	inline := `try{console.log("x")}catch(e){}`
	dist := fstest.MapFS{
		"index.html":         {Data: []byte(`<html><head><script>` + inline + `</script><script type="module" src="/assets/app.js"></script></head></html>`)},
		"privacy/index.html": {Data: []byte(`<html><script>` + inline + `</script></html>`)},
		"assets/app.js":      {Data: []byte("console.log('ok')")},
	}
	handler := NewHandler(dist)

	for _, target := range []string{"/", "/app/dashboard", "/assets/app.js"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		csp := rec.Header().Get("Content-Security-Policy")
		assert.Contains(t, csp, "script-src 'self' 'sha256-", target)
		assert.Contains(t, csp, "object-src 'none'", target)
		assert.Contains(t, csp, "frame-ancestors 'self'", target)
		assert.NotContains(t, csp, "'unsafe-eval'", target)
		assert.NotEmpty(t, rec.Header().Get("Strict-Transport-Security"), target)
	}
}

func TestInlineScriptHashes(t *testing.T) {
	dist := fstest.MapFS{
		"index.html":   {Data: []byte(`<script>alert(1)</script><script src="/a.js"></script><SCRIPT type="text/javascript">alert(1)</SCRIPT>`)},
		"a/index.html": {Data: []byte(`<script>alert(2)</script>`)},
		"assets/x.js":  {Data: []byte(`<script>not html</script>`)},
	}

	hashes := inlineScriptHashes(dist)

	// sha256("alert(1)") and sha256("alert(2)"), deduplicated; .js files and
	// scripts with src are ignored.
	assert.Equal(t, []string{
		"'sha256-4axlHpxgDbFzJObpXPFZgZhULrEGgJiud3OwxN9unHg='",
		"'sha256-bhHHL3z2vDgxUt0W3dWQOrprscmda2Y5pLsLg4GF+pI='",
	}, hashes)
}
