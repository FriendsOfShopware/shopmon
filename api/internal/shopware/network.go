package shopware

import (
	"net/http"
	"sync/atomic"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/httputil"
)

var allowPrivateNetworks atomic.Bool

// AllowPrivateNetworks controls whether shop requests may reach loopback,
// private and other non-public addresses. It is off by default so shop URLs
// get the same network guard as webhooks and SSO providers. Self-hosted
// installs that monitor shops on an internal network (and local development
// against a Docker shop) turn it on with ALLOW_PRIVATE_SHOP_URLS=true.
func AllowPrivateNetworks(allow bool) {
	allowPrivateNetworks.Store(allow)
}

// PrivateNetworksAllowed reports the current AllowPrivateNetworks setting.
func PrivateNetworksAllowed() bool {
	return allowPrivateNetworks.Load()
}

// NewHTTPClient returns the HTTP client for requests to a shop URL. Without
// AllowPrivateNetworks it refuses non-public addresses (validated at dial
// time, including every redirect hop) and only follows redirects to HTTPS.
func NewHTTPClient(timeout time.Duration) *http.Client {
	if allowPrivateNetworks.Load() {
		return httputil.NewHTTPClient(httputil.WithTimeout(timeout))
	}
	return httputil.NewSSRFSafeHTTPClient(timeout)
}

// NewUntracedHTTPClient is NewHTTPClient without HTTP client spans, for
// requests so frequent that a span each would flood tracing (uptime checks
// run every few seconds across all shops). The network guard is the same.
func NewUntracedHTTPClient(timeout time.Duration) *http.Client {
	if allowPrivateNetworks.Load() {
		return &http.Client{Timeout: timeout, Transport: http.DefaultTransport.(*http.Transport).Clone()}
	}
	return httputil.NewSecretHTTPClient(timeout)
}
