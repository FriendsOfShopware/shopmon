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
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/blocked", nil)
	require.NoError(t, err)

	resp, err := httputil.NewHTTPClient().Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.Error(t, err)
	assert.Contains(t, err.Error(), "blocked non-loopback outgoing HTTP request")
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

	// External request is routed to the mock transport.
	extReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://api.external.test/ping", nil)
	require.NoError(t, err)
	extResp, err := httputil.NewHTTPClient().Do(extReq)
	require.NoError(t, err)
	defer func() { _ = extResp.Body.Close() }()
	extBody, err := io.ReadAll(extResp.Body)
	require.NoError(t, err)
	assert.Equal(t, "mocked", string(extBody))

	// Loopback httptest.Server requests still reach the local server.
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
