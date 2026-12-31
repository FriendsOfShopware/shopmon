package shopware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	// The client tests talk to loopback httptest servers.
	AllowPrivateNetworks(true)
	os.Exit(m.Run())
}

func withPrivateNetworks(t *testing.T, allow bool) {
	t.Helper()
	prev := PrivateNetworksAllowed()
	AllowPrivateNetworks(allow)
	t.Cleanup(func() { AllowPrivateNetworks(prev) })
}

func TestNewHTTPClientBlocksPrivateAddressesByDefault(t *testing.T) {
	withPrivateNetworks(t, false)
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	for _, target := range []string{srv.URL, "http://169.254.169.254/latest/meta-data/", "http://10.0.0.1/"} {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
		require.NoError(t, err)
		_, err = NewHTTPClient(2 * time.Second).Do(req)
		require.Error(t, err, target)
		assert.Contains(t, err.Error(), "non-public address", target)
	}
	assert.Zero(t, hits)
}

func TestClientDoesNotSendCredentialsToPrivateAddresses(t *testing.T) {
	withPrivateNetworks(t, false)
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	err := NewClient(srv.URL, "id", "secret", "token").Authenticate(context.Background())
	require.Error(t, err)
	assert.Zero(t, hits)
}

func TestNewHTTPClientAllowsPrivateAddressesWhenEnabled(t *testing.T) {
	withPrivateNetworks(t, true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	resp, err := NewHTTPClient(2 * time.Second).Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
}
