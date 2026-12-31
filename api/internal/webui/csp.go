package webui

import (
	"crypto/sha256"
	"encoding/base64"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
)

// inlineScriptPattern matches <script> elements and captures their attributes
// and body. Only elements without a src attribute are inline scripts.
var inlineScriptPattern = regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script>`)

var srcAttributePattern = regexp.MustCompile(`(?i)\ssrc\s*=`)

// contentSecurityPolicy builds the policy for the embedded frontend. Scripts
// may only come from this origin, plus the inline scripts that the build put
// into the HTML files, allowed by their SHA-256 hash so no other inline script
// can run. Styles allow 'unsafe-inline' because the build inlines critical CSS
// and components set style attributes. Images allow any HTTPS source for shop
// favicons and avatars.
func contentSecurityPolicy(dist fs.FS) string {
	scriptSources := []string{"'self'"}
	scriptSources = append(scriptSources, inlineScriptHashes(dist)...)

	directives := []string{
		"default-src 'self'",
		"script-src " + strings.Join(scriptSources, " "),
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data: https:",
		"font-src 'self' data:",
		"connect-src 'self'",
		"worker-src 'self'",
		"manifest-src 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'self'",
	}
	return strings.Join(directives, "; ")
}

// inlineScriptHashes returns the CSP source expressions for every inline
// script in the HTML files of dist, sorted and without duplicates.
func inlineScriptHashes(dist fs.FS) []string {
	var hashes []string
	_ = fs.WalkDir(dist, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path.Ext(name) != ".html" {
			return nil
		}
		data, err := fs.ReadFile(dist, name)
		if err != nil {
			return nil
		}
		for _, match := range inlineScriptPattern.FindAllSubmatch(data, -1) {
			if srcAttributePattern.Match(match[1]) || len(match[2]) == 0 {
				continue
			}
			sum := sha256.Sum256(match[2])
			hashes = append(hashes, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
		}
		return nil
	})
	slices.Sort(hashes)
	return slices.Compact(hashes)
}
