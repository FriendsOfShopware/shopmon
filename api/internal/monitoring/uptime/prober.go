package uptime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/httputil"
)

// HealthCheckPath is Shopware's unauthenticated API health check. It answers
// without rendering a storefront page, so checking it often costs the shop
// next to nothing, and storefront maintenance mode does not affect it.
const HealthCheckPath = "/api/_info/health-check"

const maxBodyRead = 64 << 10

// Result is one check outcome. Err is empty on success.
type Result struct {
	OK         bool
	StatusCode int
	Latency    time.Duration
	Err        string
	// Blocked is set when the shop refused the request (401, 403 or 429):
	// a firewall, bot protection or password stands in front of it, so the
	// check says nothing about whether the shop is up.
	Blocked bool
	// Path is the escaped path of the request that got this response, after
	// redirects, so a blocked warning names what to allow.
	Path string
}

// BlockedThreshold is how many blocked checks in a row add the yellow
// "blocked" check, so one rate-limited request does not.
const BlockedThreshold = 3

func isBlockedStatus(code int) bool {
	return code == http.StatusUnauthorized || code == http.StatusForbidden || code == http.StatusTooManyRequests
}

// Prober checks one environment.
type Prober interface {
	Probe(ctx context.Context, environmentURL string) Result
}

// HTTPProber checks the Shopware API health endpoint with one shared client.
type HTTPProber struct {
	client  *http.Client
	timeout time.Duration
}

// NewHTTPProber returns a prober using client, which should carry the shop
// network guard (shopware.NewUntracedHTTPClient).
func NewHTTPProber(client *http.Client, timeout time.Duration) *HTTPProber {
	return &HTTPProber{client: client, timeout: timeout}
}

// HealthCheckURL joins the environment's API URL and the health check path.
func HealthCheckURL(environmentURL string) string {
	return strings.TrimRight(environmentURL, "/") + HealthCheckPath
}

// HealthCheckRequestPath is the path the health check requests, including a
// base path of the shop URL such as /store.
func HealthCheckRequestPath(environmentURL string) string {
	u, err := url.Parse(HealthCheckURL(environmentURL))
	if err != nil || u.Path == "" {
		return HealthCheckPath
	}
	return u.EscapedPath()
}

func (p *HTTPProber) Probe(ctx context.Context, environmentURL string) Result {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, HealthCheckURL(environmentURL), nil)
	if err != nil {
		return Result{Err: "invalid URL"}
	}
	req.Header.Set("User-Agent", httputil.UserAgentString())

	start := time.Now()
	resp, err := p.client.Do(req)
	latency := time.Since(start)
	if err != nil {
		return Result{Latency: latency, Err: classifyError(err)}
	}
	defer func() { _ = resp.Body.Close() }()
	// Drain a little so the connection can be reused; ignore the content.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyRead))

	path := ""
	if resp.Request != nil && resp.Request.URL != nil {
		path = resp.Request.URL.EscapedPath()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{
			StatusCode: resp.StatusCode,
			Latency:    latency,
			Err:        fmt.Sprintf("HTTP %d", resp.StatusCode),
			Blocked:    isBlockedStatus(resp.StatusCode),
			Path:       path,
		}
	}
	return Result{OK: true, StatusCode: resp.StatusCode, Latency: latency}
}

// classifyError turns transport errors into short reasons an owner can act on.
func classifyError(err error) string {
	msg := err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case strings.Contains(msg, "non-public address"):
		return "address is not public"
	case strings.Contains(msg, "non-HTTPS scheme"):
		return "redirects to HTTP"
	case strings.Contains(msg, "too many redirects"):
		return "too many redirects"
	}

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "DNS lookup failed"
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		if opErr.Timeout() {
			return "connect timeout"
		}
		return "connection refused or unreachable"
	}
	if strings.Contains(msg, "tls:") || strings.Contains(msg, "x509:") || strings.Contains(msg, "certificate") {
		return "TLS error"
	}
	// Anything else stays generic: the raw error can carry the request URL or
	// a redirect target, and the reason goes out in notifications.
	return ReasonRequestFailed
}

// ReasonRequestFailed is the reason for a failure no other reason covers.
const ReasonRequestFailed = "request failed"

var publicReasons = map[string]bool{
	"timeout": true, "address is not public": true, "redirects to HTTP": true,
	"too many redirects": true, "DNS lookup failed": true, "connect timeout": true,
	"connection refused or unreachable": true, "TLS error": true, "invalid URL": true,
	ReasonRequestFailed: true,
}

var httpReason = regexp.MustCompile(`^HTTP [1-5][0-9]{2}$`)

// PublicReason returns reason if it is one the prober produces and
// ReasonRequestFailed otherwise. Stored reasons from before the prober
// cleaned them can hold URLs, so anything read back for a notification goes
// through this.
func PublicReason(reason string) string {
	if publicReasons[reason] || httpReason.MatchString(reason) {
		return reason
	}
	return ReasonRequestFailed
}
