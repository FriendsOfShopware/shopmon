package middleware

import (
	"log"
	"net/http"
	"os"
	"strings"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
)

// tokenPathSegments are frontend routes whose next path segment is a secret:
// email confirmation, password reset, and invitation links.
var tokenPathSegments = map[string]bool{
	"confirm":         true,
	"forgot-password": true,
	"accept":          true,
	"reject":          true,
}

// RedactTokenPath replaces the secret segment of a link path with
// "[redacted]", dropping the query string too, so request logs don't keep
// working reset or invitation links.
func RedactTokenPath(requestURI string) string {
	path, _, _ := strings.Cut(requestURI, "?")
	segments := strings.Split(path, "/")
	for i := 0; i+1 < len(segments); i++ {
		if tokenPathSegments[segments[i]] && segments[i+1] != "" {
			segments[i+1] = "[redacted]"
			i++
		}
	}
	if redacted := strings.Join(segments, "/"); redacted != path {
		return redacted
	}
	return requestURI
}

type redactingFormatter struct {
	inner chimiddleware.LogFormatter
}

func (f redactingFormatter) NewLogEntry(r *http.Request) chimiddleware.LogEntry {
	redacted := RedactTokenPath(r.RequestURI)
	if redacted == r.RequestURI {
		return f.inner.NewLogEntry(r)
	}
	clone := r.Clone(r.Context())
	clone.RequestURI = redacted
	return f.inner.NewLogEntry(clone)
}

// Logger is chi's request logger with secrets in link paths redacted.
func Logger(next http.Handler) http.Handler {
	return chimiddleware.RequestLogger(redactingFormatter{
		inner: &chimiddleware.DefaultLogFormatter{Logger: log.New(os.Stdout, "", log.LstdFlags), NoColor: false},
	})(next)
}
