package webui

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/klauspost/compress/gzhttp"
)

// compress wraps a handler with transparent gzip/zstd content negotiation.
// gzhttp prefers zstd when the client advertises it (Accept-Encoding), falling
// back to gzip, and leaves responses untouched for clients supporting neither.
var compress = func() func(http.Handler) http.HandlerFunc {
	wrapper, err := gzhttp.NewWrapper(
		// Skip tiny responses where compression overhead outweighs the savings.
		gzhttp.MinSize(1024),
	)
	if err != nil {
		// The only error source is invalid option values, all hardcoded above,
		// so this is effectively unreachable.
		panic(err)
	}
	return wrapper
}()

func Available() bool {
	_, ok := FS()
	return ok
}

func FS() (fs.FS, bool) {
	embedded, ok := embeddedFS()
	if !ok {
		return nil, false
	}

	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		return nil, false
	}

	if _, err := fs.Stat(dist, "index.html"); err != nil {
		return nil, false
	}

	return dist, true
}

func Handler() (http.Handler, bool) {
	dist, ok := FS()
	if !ok {
		return nil, false
	}

	return NewHandler(dist), true
}

func NewHandler(dist fs.FS) http.Handler {
	files := http.FileServerFS(dist)
	csp := contentSecurityPolicy(dist)

	return compress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "" {
			r.URL.Path = "/"
		}

		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			http.NotFound(w, r)
			return
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Content-Security-Policy", csp)
		// Browsers ignore this header on plain HTTP, so it is safe to always send.
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")

		assetPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if assetPath == "." || assetPath == "" {
			serveIndex(w, r, dist)
			return
		}

		if asset, err := fs.Stat(dist, assetPath); err == nil && !asset.IsDir() {
			setCacheHeaders(w, assetPath)
			files.ServeHTTP(w, r)
			return
		}

		if looksLikeAsset(assetPath) {
			http.NotFound(w, r)
			return
		}

		// Serve prerendered HTML if available (e.g., /privacy -> privacy/index.html)
		if prerendered := assetPath + "/index.html"; assetPath != "" {
			if info, err := fs.Stat(dist, prerendered); err == nil && !info.IsDir() {
				serveFile(w, r, dist, prerendered)
				return
			}
		}

		// Check parent path prefixes for a SPA fallback (e.g., app/dashboard -> app/index.html)
		parts := strings.Split(assetPath, "/")
		for i := len(parts) - 1; i > 0; i-- {
			parentFallback := strings.Join(parts[:i], "/") + "/index.html"
			if info, err := fs.Stat(dist, parentFallback); err == nil && !info.IsDir() {
				serveFile(w, r, dist, parentFallback)
				return
			}
		}

		serveIndex(w, r, dist)
	}))
}

func serveFile(w http.ResponseWriter, r *http.Request, dist fs.FS, name string) {
	w.Header().Set("Cache-Control", "no-cache")

	data, err := fs.ReadFile(dist, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}

func serveIndex(w http.ResponseWriter, r *http.Request, dist fs.FS) {
	w.Header().Set("Cache-Control", "no-cache")

	index, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(index)
}

func setCacheHeaders(w http.ResponseWriter, assetPath string) {
	// Hashed filenames in assets/ are safe to cache forever
	if strings.HasPrefix(assetPath, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		return
	}

	// All other static files (images, fonts, icons, manifest, etc.) are
	// embedded at build time and only change on redeploy. Cache for 1 day
	// so Lighthouse is happy but updates still propagate reasonably fast.
	w.Header().Set("Cache-Control", "public, max-age=86400")
}

// spaRoutesWithDots are SPA routes whose last segment may contain a dot, such
// as SSO callbacks for providers named after their domain (sso-example.com).
var spaRoutesWithDots = []string{"auth/sso/callback/"}

func looksLikeAsset(assetPath string) bool {
	for _, prefix := range spaRoutesWithDots {
		if strings.HasPrefix(assetPath, prefix) {
			return false
		}
	}
	base := path.Base(assetPath)
	return strings.Contains(base, ".")
}
