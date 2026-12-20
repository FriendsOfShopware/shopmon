package checker

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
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
			checkTLS(context.Background(), target, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, output)

			result := output.Result()
			require.Len(t, result.Checks, 2)
			assert.Equal(t, "https.certificate_expiry", result.Checks[0].ID)
			assert.Equal(t, StatusGreen, result.Checks[0].Level)
			assert.Empty(t, result.Unavailable)
			assert.Empty(t, result.FetchErrors)
			assert.Equal(t, tt.level, result.Status)
			assert.Equal(t, "https.post_quantum", result.Checks[1].ID)
			assert.Equal(t, SourceSecurity, result.Checks[1].Source)
			assert.Equal(t, tt.message, result.Checks[1].MessageKey)
			if tt.level == StatusGreen {
				assert.Equal(t, tt.group.String(), result.Checks[1].MessageParams["group"])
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
			checkTLS(context.Background(), target, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, output)
			assert.EqualValues(t, 2, handshakes.Load())
			result := output.Result()
			if failProbe {
				require.Len(t, result.Checks, 1)
				assert.Equal(t, []UnavailableSource{{Source: SourceSecurity, IDPrefix: "https.post_quantum"}}, result.Unavailable)
				require.Len(t, result.FetchErrors, 1)
			} else {
				require.Len(t, result.Checks, 2)
				assert.Equal(t, StatusGreen, result.Checks[1].Level)
				assert.Equal(t, "X25519MLKEM768", result.Checks[1].MessageParams["group"])
			}
			assert.Equal(t, "https.certificate_expiry", result.Checks[0].ID)
			assert.Equal(t, StatusGreen, result.Checks[0].Level)
		})
	}
}

func TestCheckCertificateExpiryThreshold(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name      string
		remaining time.Duration
		level     Status
	}{
		{"more than seven days", 30 * 24 * time.Hour, StatusGreen},
		{"exactly seven days", 7 * 24 * time.Hour, StatusGreen},
		{"just below seven days", 7*24*time.Hour - time.Second, StatusYellow},
		{"less than one day", time.Hour, StatusYellow},
	} {
		t.Run(tt.name, func(t *testing.T) {
			expiresAt := now.Add(tt.remaining)
			output := NewOutput(nil)
			checkCertificateExpiry(tls.ConnectionState{PeerCertificates: []*x509.Certificate{{NotAfter: expiresAt}}}, now, output)
			result := output.Result()
			require.Len(t, result.Checks, 1)
			assert.Equal(t, "https.certificate_expiry", result.Checks[0].ID)
			assert.Equal(t, tt.level, result.Checks[0].Level)
			assert.Equal(t, SourceSecurity, result.Checks[0].Source)
			assert.Equal(t, expiresAt.Format(time.RFC3339), result.Checks[0].MessageParams["expiresAt"])
			assert.Equal(t, tt.level, result.Status)
			assert.Equal(t, StatusGreen, AggregateStatus(result.Checks, []string{"https.certificate_expiry"}))
		})
	}
}

func TestCheckTLSCertificateExpiry(t *testing.T) {
	for _, tt := range []struct {
		name      string
		notBefore time.Duration
		notAfter  time.Duration
		version   uint16
		level     Status
	}{
		{"valid", -time.Hour, 30 * 24 * time.Hour, tls.VersionTLS13, StatusGreen},
		{"expiring", -time.Hour, 6 * 24 * time.Hour, tls.VersionTLS13, StatusYellow},
		{"TLS 1.2 expiring", -time.Hour, time.Hour, tls.VersionTLS12, StatusYellow},
		{"expired", -48 * time.Hour, -time.Hour, tls.VersionTLS13, ""},
		{"not yet valid", time.Hour, 30 * 24 * time.Hour, tls.VersionTLS13, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Now()
			var handshakes atomic.Int32
			server := httpsTestServer(t, &tls.Config{
				MinVersion:   tt.version,
				MaxVersion:   tt.version,
				Certificates: []tls.Certificate{httpsTestCertificate(t, now.Add(tt.notBefore), now.Add(tt.notAfter))},
				GetConfigForClient: func(_ *tls.ClientHelloInfo) (*tls.Config, error) {
					handshakes.Add(1)
					return nil, nil
				},
			})
			target, err := url.Parse(server.URL)
			require.NoError(t, err)
			roots := x509.NewCertPool()
			roots.AddCert(server.Certificate())
			output := NewOutput(nil)
			checkTLS(t.Context(), target, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, output)
			result := output.Result()
			assert.EqualValues(t, 1, handshakes.Load(), "certificate check reuses the key-exchange handshake")
			if tt.level == "" {
				assertHTTPSUnavailable(t, result)
				var certificateError x509.CertificateInvalidError
				require.ErrorAs(t, result.FetchErrors[0].Err, &certificateError)
				assert.Equal(t, x509.Expired, certificateError.Reason)
				return
			}
			require.Len(t, result.Checks, 2)
			assert.Empty(t, result.FetchErrors)
			assert.Equal(t, "https.certificate_expiry", result.Checks[0].ID)
			assert.Equal(t, tt.level, result.Checks[0].Level)
			assert.Equal(t, server.Certificate().NotAfter.UTC().Format(time.RFC3339), result.Checks[0].MessageParams["expiresAt"])
		})
	}
}

func httpsTestCertificate(t *testing.T, notBefore, notAfter time.Time) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		DNSNames:     []string{"example.com"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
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
	checkTLS(context.Background(), target, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, output)
	result := output.Result()
	assertHTTPSUnavailable(t, result)
	var hostnameError x509.HostnameError
	assert.ErrorAs(t, result.FetchErrors[0].Err, &hostnameError)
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

func TestCheckHTTPS_ProxyEnvironment(t *testing.T) {
	if scenario := os.Getenv("SHOPMON_TEST_HTTPS_PROXY"); scenario != "" {
		testHTTPSProxyEnvironment(t, scenario)
		return
	}

	executable, err := os.Executable()
	require.NoError(t, err)
	for _, scenario := range []string{"http", "https", "classical", "https classical", "https tls12", "https tls12 classical", "https tls12 preference", "https expiring", "authentication", "rejected", "timeout", "untrusted target", "untrusted proxy", "hostname mismatch", "https hostname mismatch", "no proxy", "no proxy port"} {
		t.Run(scenario, func(t *testing.T) {
			// ProxyFromEnvironment caches settings, so each case needs a fresh process.
			cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestCheckHTTPS_ProxyEnvironment$", "-test.timeout=10s")
			cmd.Env = append(os.Environ(), "SHOPMON_TEST_HTTPS_PROXY="+scenario)
			output, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", output)
		})
	}
}

func testHTTPSProxyEnvironment(t *testing.T, scenario string) {
	t.Helper()
	hostname := "example.com"
	if scenario == "hostname mismatch" || scenario == "https hostname mismatch" {
		hostname = "shop.invalid.test"
	}
	var server *httptest.Server
	serverConfig := &tls.Config{
		MinVersion: tls.VersionTLS13,
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			assert.Equal(t, hostname, hello.ServerName)
			if scenario == "https tls12 preference" {
				config := server.TLS.Clone()
				config.GetConfigForClient = nil
				if slices.Contains(hello.SupportedCurves, tls.X25519) {
					config.CurvePreferences = []tls.CurveID{tls.X25519}
				} else {
					config.CurvePreferences = []tls.CurveID{tls.X25519MLKEM768}
				}
				return config, nil
			}
			return nil, nil
		},
	}
	if scenario == "classical" || scenario == "https classical" || scenario == "https tls12 classical" {
		serverConfig.CurvePreferences = []tls.CurveID{tls.X25519}
	}
	if scenario == "https expiring" {
		serverConfig.Certificates = []tls.Certificate{httpsTestCertificate(t, time.Now().Add(-time.Hour), time.Now().Add(6*24*time.Hour))}
	}
	server = httpsTestServer(t, serverConfig)
	target, err := url.Parse(server.URL)
	require.NoError(t, err)
	upstreamAddress := target.Host
	target.Host = net.JoinHostPort(hostname, target.Port())

	var tunnels atomic.Int32
	proxyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tunnels.Add(1)
		if !assert.Equal(t, http.MethodConnect, r.Method) || !assert.Equal(t, target.Host, r.Host) {
			http.Error(w, "invalid tunnel", http.StatusBadRequest)
			return
		}
		assert.Empty(t, r.Header.Get("Authorization"))
		if scenario == "authentication" {
			assert.Equal(t, "Basic cHJveHk6c2VjcmV0", r.Header.Get("Proxy-Authorization"))
		} else {
			assert.Empty(t, r.Header.Get("Proxy-Authorization"))
		}
		if scenario == "rejected" {
			http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
			return
		}
		if scenario == "timeout" {
			<-r.Context().Done()
			return
		}
		var dialer net.Dialer
		upstream, err := dialer.DialContext(r.Context(), "tcp", upstreamAddress)
		if !assert.NoError(t, err) {
			return
		}
		defer func() { _ = upstream.Close() }()
		client, buffer, err := w.(http.Hijacker).Hijack()
		if !assert.NoError(t, err) {
			return
		}
		defer func() { _ = client.Close() }()
		_, err = buffer.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		if !assert.NoError(t, err) || !assert.NoError(t, buffer.Flush()) {
			return
		}
		done := make(chan struct{})
		go func() {
			_, _ = io.Copy(upstream, buffer)
			_ = upstream.Close()
			close(done)
		}()
		_, _ = io.Copy(client, upstream)
		_ = client.Close()
		<-done
	})
	proxyServer := httptest.NewUnstartedServer(proxyHandler)
	proxyServer.Config.ErrorLog = slog.NewLogLogger(slog.NewTextHandler(io.Discard, nil), slog.LevelError)
	httpsProxy := scenario == "https expiring" || scenario == "https" || scenario == "https classical" || scenario == "https hostname mismatch" || scenario == "untrusted proxy" || scenario == "https tls12" || scenario == "https tls12 classical" || scenario == "https tls12 preference"
	if httpsProxy {
		proxyServer.TLS = &tls.Config{
			MinVersion:       tls.VersionTLS12,
			CurvePreferences: []tls.CurveID{tls.X25519},
			GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
				assert.Empty(t, hello.ServerName, "an IP-address proxy must not receive the shop's SNI")
				return nil, nil
			},
		}
		if scenario == "https tls12" || scenario == "https tls12 classical" || scenario == "https tls12 preference" {
			proxyServer.TLS.MaxVersion = tls.VersionTLS12
		}
		proxyServer.StartTLS()
	} else {
		proxyServer.Start()
	}
	t.Cleanup(proxyServer.Close)
	proxyURL, err := url.Parse(proxyServer.URL)
	require.NoError(t, err)
	if scenario == "authentication" {
		proxyURL.User = url.UserPassword("proxy", "secret")
	}
	for _, key := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy", "REQUEST_METHOD"} {
		t.Setenv(key, "")
	}
	t.Setenv("HTTPS_PROXY", proxyURL.String())
	switch scenario {
	case "no proxy":
		t.Setenv("NO_PROXY", "example.com")
	case "no proxy port":
		t.Setenv("NO_PROXY", target.Host)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	originalTransport := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	var directDials atomic.Int32
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == target.Host {
			directDials.Add(1)
			address = upstreamAddress
		}
		var dialer net.Dialer
		return dialer.DialContext(ctx, network, address)
	}
	roots := x509.NewCertPool()
	if scenario != "untrusted target" && scenario != "untrusted proxy" {
		roots.AddCert(server.Certificate())
	}
	if httpsProxy && scenario != "untrusted proxy" {
		roots.AddCert(proxyServer.Certificate())
	}
	ctx := t.Context()
	if scenario == "timeout" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
	}
	output := NewOutput(nil)
	checkTLS(ctx, target, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, output)
	result := output.Result()
	switch scenario {
	case "rejected", "timeout", "untrusted target", "untrusted proxy", "hostname mismatch", "https hostname mismatch":
		assertHTTPSUnavailable(t, result)
		switch scenario {
		case "timeout":
			assert.ErrorIs(t, result.FetchErrors[0].Err, context.DeadlineExceeded)
		case "hostname mismatch", "https hostname mismatch":
			var hostnameError x509.HostnameError
			assert.ErrorAs(t, result.FetchErrors[0].Err, &hostnameError)
		}

	default:
		require.Len(t, result.Checks, 2)
		assert.Equal(t, "https.certificate_expiry", result.Checks[0].ID)
		assert.Equal(t, server.Certificate().NotAfter.UTC().Format(time.RFC3339), result.Checks[0].MessageParams["expiresAt"])
		if scenario == "https expiring" {
			assert.Equal(t, StatusYellow, result.Checks[0].Level)
		} else {
			assert.Equal(t, StatusGreen, result.Checks[0].Level)
		}
		if scenario == "classical" || scenario == "https classical" || scenario == "https tls12 classical" {
			assert.Equal(t, StatusYellow, result.Checks[1].Level)
			assert.EqualValues(t, 2, tunnels.Load())
		} else {
			assert.Equal(t, StatusGreen, result.Checks[1].Level)
			assert.Equal(t, "X25519MLKEM768", result.Checks[1].MessageParams["group"])
			if scenario == "https tls12 preference" {
				assert.EqualValues(t, 2, tunnels.Load())
			}
		}
	}
	if scenario == "no proxy" || scenario == "no proxy port" {
		assert.Zero(t, tunnels.Load())
		assert.EqualValues(t, 1, directDials.Load())
	} else {
		assert.Zero(t, directDials.Load())
		if scenario != "untrusted proxy" {
			assert.Positive(t, tunnels.Load())
		}
	}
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
