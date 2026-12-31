package httputil

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// UserAgent identifies Shopmon in outbound HTTP requests so operators can
// whitelist monitoring traffic without relying on Go's default client UA.
// Prefer UserAgentString() when a versioned value is needed.
const UserAgent = "Shopmon"

var (
	userAgentOnce   sync.Once
	userAgentCached string

	testTransportWrapperMu sync.RWMutex
	testTransportWrapper   func(http.RoundTripper) http.RoundTripper
)

// SetTestTransportWrapper registers a wrapper applied to custom transports
// created by NewSSRFSafeHTTPClient and NewSecretHTTPClient. Intended only for
// testutil's outgoing-network guard; production code never sets it, leaving
// the SSRF-safe dialer and transport hierarchy untouched.
func SetTestTransportWrapper(wrapper func(http.RoundTripper) http.RoundTripper) {
	testTransportWrapperMu.Lock()
	testTransportWrapper = wrapper
	testTransportWrapperMu.Unlock()
}

func getTestTransportWrapper() func(http.RoundTripper) http.RoundTripper {
	testTransportWrapperMu.RLock()
	w := testTransportWrapper
	testTransportWrapperMu.RUnlock()
	return w
}

// UserAgentString returns "Shopmon/<version>" when a build version is available,
// otherwise the bare "Shopmon" product name. The version comes from the same
// VCS revision embedded by the Go toolchain that config.buildVersion uses.
func UserAgentString() string {
	userAgentOnce.Do(func() {
		userAgentCached = buildUserAgent(buildVersion())
	})
	return userAgentCached
}

func buildUserAgent(version string) string {
	if version == "" {
		return UserAgent
	}
	return UserAgent + "/" + version
}

// buildVersion returns the short VCS revision the binary was built from, or ""
// when build info is unavailable (e.g. go run / tests without -buildvcs).
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}

	var revision string
	var modified bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if revision == "" {
		return ""
	}
	if len(revision) > 12 {
		revision = revision[:12]
	}
	if modified {
		revision += "-dirty"
	}
	return revision
}

// userAgentTransport injects the Shopmon User-Agent on every outbound request
// unless the caller already set one explicitly.
type userAgentTransport struct {
	base http.RoundTripper
	ua   string
}

func (t *userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") == "" {
		// Clone so we never mutate a request the caller still holds.
		req = req.Clone(req.Context())
		req.Header.Set("User-Agent", t.ua)
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}

// wrapTransport adds the Shopmon User-Agent and OpenTelemetry instrumentation.
// Order: application -> userAgent -> otelhttp -> base, so the User-Agent is set
// before tracing observes the request and still applies when a custom base is used.
func wrapTransport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return &userAgentTransport{
		base: otelhttp.NewTransport(
			base,
			otelhttp.WithSpanNameFormatter(ClientSpanName),
		),
		ua: UserAgentString(),
	}
}

// NewHTTPClient returns an HTTP client with OpenTelemetry transport
// instrumentation and the Shopmon User-Agent set on every request.
func NewHTTPClient(opts ...func(*http.Client)) *http.Client {
	c := &http.Client{
		Transport: wrapTransport(http.DefaultTransport),
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// WithTimeout sets the client timeout.
func WithTimeout(d time.Duration) func(*http.Client) {
	return func(c *http.Client) {
		c.Timeout = d
	}
}

// NewSSRFSafeHTTPClient returns an HTTP client that refuses to connect to
// private, loopback, link-local, or other non-public IP addresses. Use it for
// requests whose target host is (partially) attacker-controlled, such as the
// OIDC token, JWKS, discovery and userinfo endpoints of a tenant-configured SSO
// provider.
//
// Proxies are intentionally disabled: with an HTTP(S)_PROXY set, the dialer
// would only see (and validate) the proxy address, letting a private target
// slip past the IP block. Every connection — including redirect hops — is
// validated by resolving the host and rejecting non-public IPs, and the dialed
// address is pinned to the vetted IP to defeat DNS rebinding.
func NewSSRFSafeHTTPClient(timeout time.Duration) *http.Client {
	return newSSRFSafeHTTPClient(timeout, true)
}

// NewSecretHTTPClient applies the same network protections without HTTP tracing.
// Notification URLs contain tokens in paths and queries; emitting HTTP spans
// would disclose those credentials. Delivery outcomes are recorded separately.
func NewSecretHTTPClient(timeout time.Duration) *http.Client {
	return newSSRFSafeHTTPClient(timeout, false)
}

func newSSRFSafeHTTPClient(timeout time.Duration, trace bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}

	transport := &http.Transport{
		// No proxy: see the function doc for why.
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}

			// If the host is already an IP literal, validate it directly.
			if literal := net.ParseIP(host); literal != nil {
				if !isPublicIP(literal) {
					return nil, fmt.Errorf("blocked connection to non-public address %s", literal)
				}
				return dialer.DialContext(ctx, network, addr)
			}

			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("no addresses for host %q", host)
			}

			for _, ip := range ips {
				if !isPublicIP(ip.IP) {
					return nil, fmt.Errorf("blocked connection to non-public address %s", ip.IP)
				}
			}

			// Pin to a vetted IP to avoid DNS-rebinding between check and dial.
			return dialVetted(ctx, dialer.DialContext, network, ips, port)
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}

	var base http.RoundTripper = transport
	if wrapper := getTestTransportWrapper(); wrapper != nil {
		base = wrapper(transport)
	}
	var wrapped http.RoundTripper = &userAgentTransport{base: base, ua: UserAgentString()}
	if trace {
		wrapped = wrapTransport(base)
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: wrapped,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			// This client is only used for non-loopback (production) targets, so
			// never downgrade to cleartext: require HTTPS on every redirect hop.
			// The dialer still validates the resolved IP.
			if req.URL.Scheme != "https" {
				return fmt.Errorf("refusing to follow redirect to non-HTTPS scheme %q", req.URL.Scheme)
			}
			return nil
		},
	}
}

// dialVetted connects to the first vetted address that answers, in resolver
// order. Browsers fall back to the next address the same way, so a shop whose
// first address is dead (a failed load balancer node, an IPv6 address on a
// host without an IPv6 route) must not look unreachable here.
func dialVetted(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), network string, ips []net.IPAddr, port string) (net.Conn, error) {
	var lastErr error
	for _, ip := range ips {
		conn, err := dial(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
	}
	return nil, lastErr
}

// IsLoopbackURL reports whether rawURL targets the local machine — host exactly
// "localhost" or a loopback IP literal. It deliberately does NOT match suffixes
// like "localhost.evil.com". Used to permit local-dev OIDC providers without an
// explicit config flag while keeping every non-loopback target SSRF-protected.
func IsLoopbackURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// ClientForURL returns the HTTP client appropriate for fetching rawURL. A
// loopback target (localhost / 127.0.0.1 / ::1) gets a plain client so local-dev
// IdPs work; every other target gets the SSRF-safe client. Selection is made
// per-URL so a single loopback endpoint can never downgrade requests to other
// hosts (cf. mixed-endpoint loopback-downgrade SSRF).
func ClientForURL(rawURL string, timeout time.Duration) *http.Client {
	if IsLoopbackURL(rawURL) {
		return NewHTTPClient(WithTimeout(timeout))
	}
	return NewSSRFSafeHTTPClient(timeout)
}

// ValidateHTTPSEndpoint checks that rawURL is a syntactically valid absolute
// HTTPS URL with a host. The host must not be a loopback name or a private/
// loopback IP literal. This is used to validate tenant-supplied OIDC endpoints
// at provider create/update time so a production SSO config can never persist a
// target that the login flow would reach over plain HTTP or against an internal
// address. (DNS hostnames are re-validated at dial time by
// NewSSRFSafeHTTPClient, since DNS can change between configuration and use.)
func ValidateHTTPSEndpoint(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("URL must use HTTPS")
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("URL must include a host")
	}
	if strings.EqualFold(host, "localhost") {
		return fmt.Errorf("URL must not target localhost")
	}
	if ip := net.ParseIP(host); ip != nil && !isPublicIP(ip) {
		return fmt.Errorf("URL must not target a private or loopback address")
	}
	return nil
}

// ValidateSSOEndpoint validates a stored OIDC endpoint URL just before it is
// used at login time. It accepts exactly what the runtime client selection
// honors: a loopback dev URL (any scheme), or otherwise a public HTTPS URL.
//
// This guards against SSO provider rows that predate ValidateHTTPSEndpoint or
// were inserted out-of-band (SQL, fixtures) with an http:// non-loopback or a
// private/loopback hostname — none of which ValidateHTTPSEndpoint would have
// allowed and which the SSRF-safe dialer alone wouldn't catch for cleartext or
// for private *hostnames* resolving at dial time.
func ValidateSSOEndpoint(rawURL string) error {
	if IsLoopbackURL(rawURL) {
		return nil
	}
	return ValidateHTTPSEndpoint(rawURL)
}

// nonPublicPrefixes are the IANA special-purpose ranges that are not
// globally reachable, plus multicast and the reserved 240.0.0.0/4 block.
var nonPublicPrefixes = func() []netip.Prefix {
	ranges := []string{
		// IPv4
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8",
		"169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
		"192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24",
		"203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		// IPv6
		"::/128", "::1/128", "64:ff9b:1::/48", "100::/64", "2001::/23",
		"2001:db8::/32", "3fff::/20", "5f00::/16", "fc00::/7", "fe80::/10",
		"fec0::/10", "ff00::/8",
	}
	prefixes := make([]netip.Prefix, len(ranges))
	for i, r := range ranges {
		prefixes[i] = netip.MustParsePrefix(r)
	}
	return prefixes
}()

var (
	nat64Prefix = netip.MustParsePrefix("64:ff9b::/96")
	sixToFour   = netip.MustParsePrefix("2002::/16")
)

// isPublicIP reports whether the IP is a globally routable public address.
// IPv6 forms that carry an IPv4 address (mapped, NAT64, 6to4) are judged by
// that IPv4 address.
func isPublicIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if addr.Is6() {
		raw := addr.As16()
		switch {
		case nat64Prefix.Contains(addr):
			addr = netip.AddrFrom4([4]byte(raw[12:16]))
		case sixToFour.Contains(addr):
			addr = netip.AddrFrom4([4]byte(raw[2:6]))
		}
	}
	for _, prefix := range nonPublicPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}
