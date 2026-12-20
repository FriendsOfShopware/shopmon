package checker

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckHTTPS_SkipsNonHTTPS(t *testing.T) {
	for _, shopURL := range []string{"", "http://127.0.0.1:1", "http://example.test/shop", "ftp://example.test"} {
		t.Run(shopURL, func(t *testing.T) {
			output := NewOutput(nil)
			checkHTTPS(context.Background(), Input{URL: shopURL}, output)
			result := output.Result()
			assert.Empty(t, result.Checks)
			assert.Empty(t, result.Unavailable)
			assert.Empty(t, result.FetchErrors)
		})
	}
}

func TestCheckHTTPS_InvalidURL(t *testing.T) {
	for _, shopURL := range []string{"https://", "https://example.test:invalid", "https://%"} {
		t.Run(shopURL, func(t *testing.T) {
			output := NewOutput(nil)
			checkHTTPS(context.Background(), Input{URL: shopURL}, output)
			assertHTTPSUnavailable(t, output.Result())
		})
	}
}

func TestCheckPostQuantumTLS(t *testing.T) {
	tests := []struct {
		name    string
		group   tls.CurveID
		version uint16
		level   Status
		message string
	}{
		{"X25519 ML-KEM", tls.X25519MLKEM768, tls.VersionTLS13, StatusGreen, "check.https.postQuantumSupported"},
		{"P256 ML-KEM", tls.SecP256r1MLKEM768, tls.VersionTLS13, StatusGreen, "check.https.postQuantumSupported"},
		{"P384 ML-KEM", tls.SecP384r1MLKEM1024, tls.VersionTLS13, StatusGreen, "check.https.postQuantumSupported"},
		{"ML-KEM", tls.MLKEM1024, tls.VersionTLS13, StatusGreen, "check.https.postQuantumSupported"},
		{"TLS 1.3 classical only", tls.X25519, tls.VersionTLS13, StatusYellow, "check.https.postQuantumUnsupported"},
		{"TLS 1.2", tls.X25519, tls.VersionTLS12, StatusYellow, "check.https.postQuantumUnsupported"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httpsTestServer(t, &tls.Config{
				MinVersion:       tt.version,
				MaxVersion:       tt.version,
				CurvePreferences: []tls.CurveID{tt.group},
			})
			target, err := url.Parse(server.URL + "/shop?ignored=true")
			require.NoError(t, err)
			roots := x509.NewCertPool()
			roots.AddCert(server.Certificate())
			output := NewOutput(nil)
			checkPostQuantumTLS(context.Background(), target, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, output)

			result := output.Result()
			require.Len(t, result.Checks, 1)
			assert.Empty(t, result.Unavailable)
			assert.Empty(t, result.FetchErrors)
			assert.Equal(t, tt.level, result.Status)
			assert.Equal(t, "https.post_quantum", result.Checks[0].ID)
			assert.Equal(t, SourceSecurity, result.Checks[0].Source)
			assert.Equal(t, tt.message, result.Checks[0].MessageKey)
			if tt.level == StatusGreen {
				assert.Equal(t, tt.group.String(), result.Checks[0].MessageParams["group"])
			} else {
				assert.Equal(t, StatusGreen, AggregateStatus(result.Checks, []string{"https.post_quantum"}))
			}
		})
	}
}

func TestCheckPostQuantumTLS_ClassicalPreference(t *testing.T) {
	for _, failProbe := range []bool{false, true} {
		t.Run(map[bool]string{false: "supports PQ", true: "probe internal error"}[failProbe], func(t *testing.T) {
			var server *httptest.Server
			var handshakes atomic.Int32
			server = httpsTestServer(t, &tls.Config{
				MinVersion: tls.VersionTLS13,
				GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
					handshakes.Add(1)
					config := server.TLS.Clone()
					config.GetConfigForClient = nil
					if slices.Contains(hello.SupportedCurves, tls.X25519) {
						config.CurvePreferences = []tls.CurveID{tls.X25519}
					} else {
						if failProbe {
							return nil, errors.New("server internal error")
						}
						config.CurvePreferences = []tls.CurveID{tls.X25519MLKEM768}
					}
					return config, nil
				},
			})
			target, err := url.Parse(server.URL)
			require.NoError(t, err)
			roots := x509.NewCertPool()
			roots.AddCert(server.Certificate())
			output := NewOutput(nil)
			checkPostQuantumTLS(context.Background(), target, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, output)
			assert.EqualValues(t, 2, handshakes.Load())
			result := output.Result()
			if failProbe {
				assertHTTPSUnavailable(t, result)
			} else {
				require.Len(t, result.Checks, 1)
				assert.Equal(t, StatusGreen, result.Checks[0].Level)
				assert.Equal(t, "X25519MLKEM768", result.Checks[0].MessageParams["group"])
			}
		})
	}
}

func TestCheckHTTPS_UntrustedCertificate(t *testing.T) {
	server := httpsTestServer(t, &tls.Config{MinVersion: tls.VersionTLS13})
	output := NewOutput(nil)
	checkHTTPS(context.Background(), Input{URL: server.URL}, output)
	assertHTTPSUnavailable(t, output.Result())
}

func TestCheckPostQuantumTLS_HostnameMismatch(t *testing.T) {
	server := httpsTestServer(t, &tls.Config{MinVersion: tls.VersionTLS13})
	target, err := url.Parse(server.URL)
	require.NoError(t, err)
	target.Host = net.JoinHostPort("localhost", target.Port())
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	output := NewOutput(nil)
	checkPostQuantumTLS(context.Background(), target, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, output)
	assertHTTPSUnavailable(t, output.Result())
}

func TestCheckHTTPS_Unreachable(t *testing.T) {
	server := httpsTestServer(t, &tls.Config{MinVersion: tls.VersionTLS13})
	server.Close()
	output := NewOutput(nil)
	checkHTTPS(context.Background(), Input{URL: server.URL}, output)
	assertHTTPSUnavailable(t, output.Result())
}

func TestCheckHTTPS_Canceled(t *testing.T) {
	server := httpsTestServer(t, &tls.Config{MinVersion: tls.VersionTLS13})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	output := NewOutput(nil)
	checkHTTPS(ctx, Input{URL: server.URL}, output)
	assertHTTPSUnavailable(t, output.Result())
}

func TestCheckHTTPS_Timeout(t *testing.T) {
	var listenConfig net.ListenConfig
	listener, err := listenConfig.Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	output := NewOutput(nil)
	checkHTTPS(ctx, Input{URL: "https://" + listener.Addr().String()}, output)
	result := output.Result()
	assertHTTPSUnavailable(t, result)
	assert.ErrorIs(t, result.FetchErrors[0].Err, context.DeadlineExceeded)
}

func httpsTestServer(t *testing.T, config *tls.Config) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Error("TLS probe must not send HTTP requests")
	}))
	server.Config.ErrorLog = slog.NewLogLogger(slog.NewTextHandler(io.Discard, nil), slog.LevelError)
	server.TLS = config
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}

func assertHTTPSUnavailable(t *testing.T, result Result) {
	t.Helper()
	assert.Empty(t, result.Checks)
	assert.Equal(t, []UnavailableSource{{Source: SourceSecurity, IDPrefix: prefixHTTPS}}, result.Unavailable)
	require.Len(t, result.FetchErrors, 1)
	assert.Equal(t, "https", result.FetchErrors[0].Dataset)
	assert.Error(t, result.FetchErrors[0].Err)
	assert.False(t, result.Unavailable[0].Owns(SourceSecurity, "security.CVE-2026-1"))
}
