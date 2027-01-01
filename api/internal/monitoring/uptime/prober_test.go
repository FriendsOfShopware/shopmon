package uptime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHealthCheckURL(t *testing.T) {
	assert.Equal(t, "https://shop.example/api/_info/health-check", HealthCheckURL("https://shop.example/"))
	assert.Equal(t, "https://shop.example/sub/api/_info/health-check", HealthCheckURL("https://shop.example/sub"))
}

func TestHTTPProber(t *testing.T) {
	var gotPath, gotUA string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUA = r.UserAgent()
		w.WriteHeader(status)
	}))
	defer srv.Close()

	p := NewHTTPProber(srv.Client(), 2*time.Second)
	res := p.Probe(context.Background(), srv.URL+"/")
	assert.True(t, res.OK)
	assert.Equal(t, 200, res.StatusCode)
	assert.Empty(t, res.Err)
	assert.Equal(t, HealthCheckPath, gotPath)
	assert.Contains(t, gotUA, "Shopmon")

	status = http.StatusServiceUnavailable
	res = p.Probe(context.Background(), srv.URL)
	assert.False(t, res.OK)
	assert.Equal(t, 503, res.StatusCode)
	assert.Equal(t, "HTTP 503", res.Err)
	assert.False(t, res.Blocked, "a 503 is an outage, not a block")

	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests} {
		status = code
		res = p.Probe(context.Background(), srv.URL)
		assert.False(t, res.OK)
		assert.True(t, res.Blocked, code)
	}
}

func TestHTTPProberTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))
	defer srv.Close()
	defer close(block)

	res := NewHTTPProber(srv.Client(), 50*time.Millisecond).Probe(context.Background(), srv.URL)
	require.False(t, res.OK)
	assert.Equal(t, "timeout", res.Err)
}

func TestHTTPProberConnectionRefused(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	res := NewHTTPProber(http.DefaultClient, time.Second).Probe(context.Background(), url)
	assert.False(t, res.OK)
	assert.Equal(t, "connection refused or unreachable", res.Err)
}

func TestHTTPCanaries(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	defer ok.Close()
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()

	now := testNow
	c := NewHTTPCanaries([]string{ok.URL, ok.URL, deadURL}, http.DefaultClient, 30*time.Second)
	c.now = func() time.Time { return now }
	assert.True(t, c.Healthy(context.Background()), "two of three answering is healthy, any status counts")

	c = NewHTTPCanaries([]string{ok.URL, deadURL, deadURL}, http.DefaultClient, 30*time.Second)
	c.now = func() time.Time { return now }
	assert.False(t, c.Healthy(context.Background()))

	// Cached until the TTL passes.
	c.urls = []string{ok.URL}
	assert.False(t, c.Healthy(context.Background()))
	now = now.Add(31 * time.Second)
	assert.True(t, c.Healthy(context.Background()))

	assert.True(t, NewHTTPCanaries(nil, http.DefaultClient, time.Second).Healthy(context.Background()))
}

func TestCanaryURLs(t *testing.T) {
	assert.Equal(t, []string{"https://a", "https://b"}, CanaryURLs([]string{" https://a", "", "https://b "}))
	assert.Nil(t, CanaryURLs([]string{"off"}))
	assert.Empty(t, CanaryURLs(nil))
}

func TestClassifyErrorKeepsUnknownErrorsGeneric(t *testing.T) {
	// The raw text can hold the URL or a redirect target with secrets in it,
	// and the reason is sent out in notifications.
	err := errors.New(`Get "https://shop.example/next?token=secret": unexpected EOF`)
	assert.Equal(t, ReasonRequestFailed, classifyError(err))
}

func TestPublicReasonDropsUnknownText(t *testing.T) {
	assert.Equal(t, "timeout", PublicReason("timeout"))
	assert.Equal(t, "HTTP 503", PublicReason("HTTP 503"))
	// Stored by the phase-one prober before errors were cleaned.
	assert.Equal(t, ReasonRequestFailed, PublicReason(`Get "https://shop.example/?token=secret": EOF`))
}

func TestHealthCheckRequestPathKeepsTheBasePath(t *testing.T) {
	assert.Equal(t, "/api/_info/health-check", HealthCheckRequestPath("https://shop.example"))
	assert.Equal(t, "/store/api/_info/health-check", HealthCheckRequestPath("https://shop.example/store/"))
}

func TestHTTPProberReportsThePathAfterRedirects(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == HealthCheckPath {
			http.Redirect(w, r, "/shop%20api/health", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	p := NewHTTPProber(srv.Client(), time.Second)
	res := p.Probe(context.Background(), srv.URL)
	assert.True(t, res.Blocked)
	assert.Equal(t, "/shop%20api/health", res.Path)
}
