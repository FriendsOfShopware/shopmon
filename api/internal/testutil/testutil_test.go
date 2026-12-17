package testutil

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/httputil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOutgoingHTTPGuardBlocksExternalRequests(t *testing.T) {
	for _, tc := range []struct {
		name   string
		client *http.Client
	}{
		{"NewHTTPClient", httputil.NewHTTPClient()},
		{"NewSSRFSafeHTTPClient", httputil.NewSSRFSafeHTTPClient(time.Second)},
		{"NewSecretHTTPClient", httputil.NewSecretHTTPClient(time.Second)},
		{"ClientForURL", httputil.ClientForURL("https://idp.example.com/.well-known/openid-configuration", time.Second)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://idp.example.com/blocked", nil)
			require.NoError(t, err)

			resp, err := tc.client.Do(req)
			if resp != nil {
				_ = resp.Body.Close()
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "blocked non-loopback outgoing HTTP request")
		})
	}
}

func TestOutgoingHTTPGuardAllowsLoopbackAndMockTransport(t *testing.T) {
	loopback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(loopback.Close)

	MockHTTPTransport(t, RoundTripFunc(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "api.external.test", req.URL.Host)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader("mocked")),
			Request:    req,
		}, nil
	}))

	// External requests via both NewHTTPClient and SSRF-safe/secret clients are
	// routed to the mock transport.
	for _, client := range []*http.Client{
		httputil.NewHTTPClient(),
		httputil.NewSSRFSafeHTTPClient(time.Second),
		httputil.NewSecretHTTPClient(time.Second),
		httputil.ClientForURL("https://api.external.test/ping", time.Second),
	} {
		extReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://api.external.test/ping", nil)
		require.NoError(t, err)
		extResp, err := client.Do(extReq)
		require.NoError(t, err)
		extBody, err := io.ReadAll(extResp.Body)
		_ = extResp.Body.Close()
		require.NoError(t, err)
		assert.Equal(t, "mocked", string(extBody))
	}

	// SSRF-safe client still rejects loopback targets via its own dialer.
	ssrfLoopbackReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, loopback.URL, nil)
	require.NoError(t, err)
	ssrfResp, err := httputil.NewSSRFSafeHTTPClient(time.Second).Do(ssrfLoopbackReq)
	if ssrfResp != nil {
		_ = ssrfResp.Body.Close()
	}
	require.Error(t, err)
	assert.Contains(t, err.Error(), "blocked connection")

	// Loopback httptest.Server requests on plain clients still reach the local server.
	localResp, err := Get(t, loopback.URL)
	require.NoError(t, err)
	defer func() { _ = localResp.Body.Close() }()
	localBody, err := io.ReadAll(localResp.Body)
	require.NoError(t, err)
	assert.Equal(t, "ok", string(localBody))
}

func TestMemStateStoreConsumeOnceAndExpiry(t *testing.T) {
	store := newMemStateStore()

	require.NoError(t, store.Set(t.Context(), "k1", map[string]string{"a": "b"}, time.Minute))

	var got map[string]string
	require.NoError(t, store.Get(t.Context(), "k1", &got))
	assert.Equal(t, map[string]string{"a": "b"}, got)

	// Second read fails (consume-once).
	require.Error(t, store.Get(t.Context(), "k1", &got))

	// Expired key fails.
	require.NoError(t, store.Set(t.Context(), "expired", "val", -time.Second))
	var s string
	require.Error(t, store.Get(t.Context(), "expired", &s))
}
