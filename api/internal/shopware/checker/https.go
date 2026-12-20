package checker

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"time"

	"go.opentelemetry.io/otel"
)

var postQuantumGroups = []tls.CurveID{
	tls.X25519MLKEM768,
	tls.SecP256r1MLKEM768,
	tls.SecP384r1MLKEM1024,
	tls.MLKEM1024,
}

func checkHTTPS(ctx context.Context, input Input, output *Output) {
	if input.URL == "" {
		return
	}
	target, err := url.Parse(input.URL)
	if err != nil {
		recordHTTPSUnavailable(ctx, output, prefixHTTPS, fmt.Errorf("parse shop URL: %w", err))
		return
	}
	if target.Scheme != "https" {
		return
	}
	if target.Hostname() == "" {
		recordHTTPSUnavailable(ctx, output, prefixHTTPS, errors.New("HTTPS shop URL has no hostname"))
		return
	}

	checkTLS(ctx, target, &tls.Config{MinVersion: tls.VersionTLS12}, output)
}

func checkTLS(ctx context.Context, target *url.URL, config *tls.Config, output *Output) {
	ctx, span := otel.Tracer("shopmon/checker").Start(ctx, "https.check")
	defer span.End()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	port := target.Port()
	if port == "" {
		port = "443"
	}
	address := net.JoinHostPort(target.Hostname(), port)
	config = config.Clone()
	config.CurvePreferences = append(slices.Clone(postQuantumGroups), tls.X25519, tls.CurveP256, tls.CurveP384, tls.CurveP521)

	state, err := tlsHandshake(ctx, address, config)
	if err != nil {
		recordHTTPSUnavailable(ctx, output, prefixHTTPS, err)
		return
	}
	checkCertificateExpiry(state, time.Now(), output)
	if slices.Contains(postQuantumGroups, state.CurveID) {
		output.Success(prefixHTTPS+"post_quantum", "check.https.postQuantumSupported", map[string]any{"group": state.CurveID.String()}, SourceSecurity, "")
		return
	}

	if state.Version == tls.VersionTLS13 {
		// A server may prefer a classical group even when it supports a post-quantum one.
		config.MinVersion = tls.VersionTLS13
		config.CurvePreferences = slices.Clone(postQuantumGroups)
		state, err = tlsHandshake(ctx, address, config)
		if err == nil {
			output.Success(prefixHTTPS+"post_quantum", "check.https.postQuantumSupported", map[string]any{"group": state.CurveID.String()}, SourceSecurity, "")
			return
		}
		var alert *net.OpError
		if !errors.As(err, &alert) || alert.Op != "remote error" ||
			(alert.Err.Error() != "tls: handshake failure" && alert.Err.Error() != "tls: protocol version not supported") {
			recordHTTPSUnavailable(ctx, output, prefixHTTPS+"post_quantum", err)
			return
		}
	}

	output.Warning(prefixHTTPS+"post_quantum", "check.https.postQuantumUnsupported", nil, SourceSecurity, "")
}

func checkCertificateExpiry(state tls.ConnectionState, now time.Time, output *Output) {
	expiresAt := state.PeerCertificates[0].NotAfter
	params := map[string]any{"expiresAt": expiresAt.UTC().Format(time.RFC3339)}
	if expiresAt.Sub(now) < 7*24*time.Hour {
		output.Warning(prefixHTTPS+"certificate_expiry", "check.https.certificateExpiring", params, SourceSecurity, "")
		return
	}
	output.Success(prefixHTTPS+"certificate_expiry", "check.https.certificateValid", params, SourceSecurity, "")
}

func tlsHandshake(ctx context.Context, address string, config *tls.Config) (tls.ConnectionState, error) {
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if defaultTransport, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = defaultTransport.Clone()
	}
	if transport.Proxy != nil {
		// NewClientConn omits the port when consulting Proxy, breaking port-specific NO_PROXY entries.
		req := (&http.Request{Method: http.MethodGet, URL: &url.URL{Scheme: "https", Host: address}, Host: address}).WithContext(ctx)
		proxyURL, err := transport.Proxy(req)
		if err != nil {
			return tls.ConnectionState{}, fmt.Errorf("resolve HTTPS proxy: %w", err)
		}
		transport.Proxy = http.ProxyURL(proxyURL)
		if proxyURL != nil && proxyURL.Scheme == "https" {
			// The shop's PQ-only retry must not restrict the proxy's TLS negotiation.
			proxyTLSConfig := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: config.RootCAs, ServerName: proxyURL.Hostname()}
			dialContext := transport.DialContext
			if dialContext == nil {
				dialContext = (&net.Dialer{}).DialContext
			}
			transport.DialTLSContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				conn, err := dialContext(ctx, network, address)
				if err != nil {
					return nil, fmt.Errorf("connect HTTPS proxy: %w", err)
				}
				proxyConn := tls.Client(conn, proxyTLSConfig)
				if err := proxyConn.HandshakeContext(ctx); err != nil {
					_ = proxyConn.Close()
					return nil, fmt.Errorf("negotiate HTTPS proxy TLS: %w", err)
				}
				return proxyConn, nil
			}
		}
	}
	transport.TLSClientConfig = config
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	var state tls.ConnectionState
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		TLSHandshakeDone: func(s tls.ConnectionState, _ error) {
			state = s
		},
	})
	conn, err := transport.NewClientConn(ctx, "https", address)
	if err != nil {
		return tls.ConnectionState{}, fmt.Errorf("probe HTTPS: %w", err)
	}
	defer func() { _ = conn.Close() }()
	return state, nil
}

func recordHTTPSUnavailable(ctx context.Context, output *Output, idPrefix string, err error) {
	slog.ErrorContext(ctx, "failed to check HTTPS", "error", err)
	output.RecordFetchError("https", err)
	output.MarkUnavailable(SourceSecurity, idPrefix)
}
