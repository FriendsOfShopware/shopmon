package sitespeed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/config"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	goqueue "github.com/shyim/go-queue"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

type repositoryStub struct {
	environments []queries.GetEnvironmentsWithSitespeedEnabledRow
	err          error
	inserted     int
}

func (r *repositoryStub) GetEnvironmentsWithSitespeedEnabled(context.Context) ([]queries.GetEnvironmentsWithSitespeedEnabledRow, error) {
	return r.environments, r.err
}
func (r *repositoryStub) InsertEnvironmentSitespeed(context.Context, queries.InsertEnvironmentSitespeedParams) error {
	r.inserted++
	return nil
}
func (r *repositoryStub) UpdateEnvironmentImage(context.Context, queries.UpdateEnvironmentImageParams) error {
	return nil
}

func TestNormalizeURLs(t *testing.T) {
	for _, value := range []string{"", "  ", "ftp://example.com", "file:///etc/passwd", "https:///path", "https://user:secret@example.com", "://bad"} {
		t.Run(value, func(t *testing.T) {
			_, err := NormalizeURLs([]string{value})
			require.ErrorIs(t, err, ErrInvalidURL)
			assert.Contains(t, err.Error(), "entry 1")
			assert.NotContains(t, err.Error(), "user:secret")
		})
	}
	values, err := NormalizeURLs([]string{" https://example.com/path ", "http://localhost:8000"})
	require.NoError(t, err)
	assert.Equal(t, []string{"https://example.com/path", "http://localhost:8000"}, values)
	_, err = NormalizeURLs(nil)
	require.NoError(t, err)
}

func TestObsoleteJobsAreSkipped(t *testing.T) {
	for _, environments := range [][]queries.GetEnvironmentsWithSitespeedEnabledRow{nil, {{ID: 2}}} {
		repo := &repositoryStub{environments: environments}
		require.NoError(t, NewService(repo, &config.Config{}).Scrape(context.Background(), 1))
		assert.Zero(t, repo.inserted)
	}
	repo := &repositoryStub{err: errors.New("database unavailable")}
	require.Error(t, NewService(repo, &config.Config{}).Scrape(context.Background(), 1))
}

func TestSitespeedFailureClassification(t *testing.T) {
	for _, status := range []int{200, 301, 400, 401, 403, 404, 408, 422, 429, 500, 502, 504} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if serveHealthz(w, r) {
					return
				}
				calls++
				assert.Equal(t, http.MethodPost, r.Method)
				w.WriteHeader(status)
				if status == 200 {
					_, _ = w.Write([]byte(`{"ttfb":123}`))
				} else {
					_, _ = w.Write([]byte("secret upstream body"))
				}
			}))
			defer upstream.Close()
			repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 1, Url: "https://example.com"}}}
			svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "secret"})
			svc.sleep = func(context.Context, time.Duration) error { return nil }
			err := svc.Scrape(context.Background(), 1)
			if status == 200 {
				require.NoError(t, err)
				assert.Equal(t, 1, repo.inserted)
				assert.Equal(t, 1, calls)
				return
			}
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "secret")
			assert.Zero(t, repo.inserted)
			if status >= 500 {
				assert.Equal(t, upstreamMaxAttempts, calls)
				assert.True(t, goqueue.IsUnrecoverable(err))
				assert.ErrorIs(t, err, errUpstreamExhausted)
				assert.NotErrorIs(t, err, ErrInvalidURL)
				return
			}
			assert.Equal(t, 1, calls)
			assert.Equal(t, status < 500 && status != 408 && status != 429, goqueue.IsUnrecoverable(err))
			assert.NotErrorIs(t, err, errUpstreamExhausted)
		})
	}
}

func TestInvalidStoredConfigurationNeverCallsUpstream(t *testing.T) {
	for _, raw := range []json.RawMessage{json.RawMessage(`[""]`), json.RawMessage(`["ftp://example.com"]`), json.RawMessage(`broken`)} {
		repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 1, Url: "https://example.com", SitespeedUrls: raw}}}
		err := NewService(repo, &config.Config{SitespeedEndpoint: "https://example.invalid", SitespeedAPIKey: "secret"}).Scrape(context.Background(), 1)
		require.Error(t, err)
		assert.True(t, goqueue.IsUnrecoverable(err))
		assert.Zero(t, repo.inserted)
	}
}

func TestSitespeedConnectionFailuresRemainRetryable(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	endpoint := upstream.URL
	upstream.Close()
	for _, cancelled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		if cancelled {
			cancel()
		}
		repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 1, Url: "https://example.com"}}}
		err := NewService(repo, &config.Config{SitespeedEndpoint: endpoint, SitespeedAPIKey: "secret"}).Scrape(ctx, 1)
		cancel()
		require.Error(t, err)
		assert.False(t, goqueue.IsUnrecoverable(err))
		assert.Zero(t, repo.inserted)
	}
}

func TestTransient503ThenSuccess(t *testing.T) {
	const shopURL = "https://shop.example/private-path"
	const apiKey = "api-key-secret"
	statuses := []int{http.StatusServiceUnavailable, http.StatusServiceUnavailable, http.StatusOK}
	var calls int
	var healthzCalls int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			healthzCalls++
			assert.Equal(t, http.MethodGet, r.Method)
			assert.Empty(t, r.Header.Get("Authorization"))
			w.WriteHeader(http.StatusOK)
			return
		}
		calls++
		assert.Equal(t, "/api/result/prod-environment-1", r.URL.Path)
		assert.Equal(t, "Bearer "+apiKey, r.Header.Get("Authorization"))
		status := statuses[calls-1]
		w.WriteHeader(status)
		if status == http.StatusOK {
			_, _ = w.Write([]byte(`{"ttfb":10}`))
			return
		}
		_, _ = w.Write([]byte("secret upstream body"))
	}))
	defer upstream.Close()

	var delays []time.Duration
	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 1, Url: shopURL}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: apiKey, SitespeedPrefix: "prod-"})
	svc.sleep = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}

	logs := captureLogs(t)
	ctx, span := testSpan(t, "SitespeedScrape process")
	ctx = goqueue.WithEnvelope(ctx, &goqueue.Envelope{ID: "msg-902"})
	err := svc.Scrape(ctx, 1)
	span.End()

	require.NoError(t, err)
	assert.Equal(t, 3, calls)
	assert.Equal(t, 3, healthzCalls)
	assert.Equal(t, []time.Duration{15 * time.Second, 30 * time.Second}, delays)
	assert.Equal(t, 1, repo.inserted)
	assert.NotContains(t, logs.String(), "sitespeed measurement failed")
	assert.Contains(t, logs.String(), "status=503")
	assert.Contains(t, logs.String(), "status=200")
	assert.Contains(t, logs.String(), "durationMs=")
	assert.Contains(t, logs.String(), "recordId=prod-environment-1")
	assert.Contains(t, logs.String(), "messageId=msg-902")
	assert.NotContains(t, logs.String(), shopURL)
	assert.NotContains(t, logs.String(), "secret upstream body")
	assert.NotContains(t, logs.String(), apiKey)
	attrs := spanAttributes(span.(sdktrace.ReadOnlySpan))
	assert.Equal(t, int64(http.StatusOK), attrs["sitespeed.upstream.status"].AsInt64())
	assert.Equal(t, int64(3), attrs["sitespeed.attempts"].AsInt64())
	assert.Equal(t, "prod-environment-1", attrs["sitespeed.record_id"].AsString())
}

func TestTransient500ExhaustsRetries(t *testing.T) {
	const shopURL = "https://shop.example/private-path"
	const apiKey = "api-key-secret"
	var calls int
	var healthzCalls int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveHealthz(w, r) {
			healthzCalls++
			return
		}
		calls++
		assert.Equal(t, "/api/result/prod-environment-7", r.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("secret upstream body"))
	}))
	defer upstream.Close()

	var delays []time.Duration
	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 7, Url: shopURL}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: apiKey, SitespeedPrefix: "prod-"})
	svc.sleep = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}

	logs := captureLogs(t)
	ctx, span := testSpan(t, "SitespeedScrape process")
	ctx = goqueue.WithEnvelope(ctx, &goqueue.Envelope{ID: "msg-500"})
	err := svc.Scrape(ctx, 7)
	span.End()

	require.Error(t, err)
	assert.Equal(t, upstreamMaxAttempts, calls)
	assert.Equal(t, upstreamMaxAttempts, healthzCalls)
	assert.Equal(t, []time.Duration{15 * time.Second, 30 * time.Second, 60 * time.Second}, delays)
	assert.True(t, goqueue.IsUnrecoverable(err))
	assert.ErrorIs(t, err, errUpstreamExhausted)
	assert.NotErrorIs(t, err, ErrInvalidURL)
	assert.Contains(t, err.Error(), "HTTP 500")
	assert.NotContains(t, err.Error(), "secret")
	assert.NotContains(t, err.Error(), shopURL)
	assert.Zero(t, repo.inserted)
	text := logs.String()
	assert.Contains(t, text, "sitespeed measurement failed")
	assert.Contains(t, text, "status=500")
	assert.Contains(t, text, "durationMs=")
	assert.Contains(t, text, "attempts=4")
	assert.Contains(t, text, "recordId=prod-environment-7")
	assert.Contains(t, text, "messageId=msg-500")
	assert.NotContains(t, text, shopURL)
	assert.NotContains(t, text, "secret upstream body")
	assert.NotContains(t, text, apiKey)
	attrs := spanAttributes(span.(sdktrace.ReadOnlySpan))
	assert.Equal(t, int64(http.StatusInternalServerError), attrs["sitespeed.upstream.status"].AsInt64())
	assert.Equal(t, int64(upstreamMaxAttempts), attrs["sitespeed.attempts"].AsInt64())
	assert.Equal(t, "prod-environment-7", attrs["sitespeed.record_id"].AsString())
}

func TestInvalidURLIsNotRetriedAsUpstreamFailure(t *testing.T) {
	const shopURL = "https://shop.example/private-path"
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls++
	}))
	defer upstream.Close()

	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{
		ID:            1,
		Url:           shopURL,
		SitespeedUrls: json.RawMessage(`["ftp://files.example/secret"]`),
	}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "api-key-secret", SitespeedPrefix: "prod-"})
	logs := captureLogs(t)
	err := svc.Scrape(context.Background(), 1)

	require.Error(t, err)
	assert.Zero(t, calls)
	assert.True(t, goqueue.IsUnrecoverable(err))
	assert.ErrorIs(t, err, ErrInvalidURL)
	assert.NotErrorIs(t, err, errUpstreamExhausted)
	assert.NotContains(t, err.Error(), "ftp://files.example/secret")
	assert.NotContains(t, err.Error(), shopURL)
	assert.NotContains(t, logs.String(), "sitespeed measurement failed")
	assert.NotContains(t, logs.String(), shopURL)
	assert.Zero(t, repo.inserted)
}

func TestRetryWaitCancellationStaysRetryable(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer upstream.Close()

	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 1, Url: "https://shop.example/private-path"}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "api-key-secret"})
	ctx, cancel := context.WithCancel(context.Background())
	svc.sleep = func(sleepCtx context.Context, _ time.Duration) error {
		cancel()
		return sleepCtx.Err()
	}

	logs := captureLogs(t)
	err := svc.Scrape(ctx, 1)
	cancel()

	require.Error(t, err)
	assert.Equal(t, 1, calls)
	assert.False(t, goqueue.IsUnrecoverable(err))
	assert.NotErrorIs(t, err, errUpstreamExhausted)
	assert.NotErrorIs(t, err, ErrInvalidURL)
	assert.ErrorIs(t, err, context.Canceled)
	assert.NotContains(t, logs.String(), "sitespeed measurement failed")
	assert.Zero(t, repo.inserted)
}

func TestPreflight503ThenAnalysis(t *testing.T) {
	const shopURL = "https://shop.example/private-path"
	const apiKey = "api-key-secret"
	healthzStatuses := []int{http.StatusServiceUnavailable, http.StatusServiceUnavailable, http.StatusOK}
	var healthzCalls int
	var posts int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			healthzCalls++
			assert.Equal(t, http.MethodGet, r.Method)
			assert.Empty(t, r.Header.Get("Authorization"))
			w.WriteHeader(healthzStatuses[healthzCalls-1])
			_, _ = w.Write([]byte("secret upstream body"))
			return
		}
		posts++
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/api/result/prod-environment-1", r.URL.Path)
		assert.Equal(t, "Bearer "+apiKey, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ttfb":10}`))
	}))
	defer upstream.Close()

	var delays []time.Duration
	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 1, Url: shopURL}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: apiKey, SitespeedPrefix: "prod-"})
	svc.sleep = func(_ context.Context, delay time.Duration) error {
		delays = append(delays, delay)
		return nil
	}

	logs := captureLogs(t)
	err := svc.Scrape(goqueue.WithEnvelope(context.Background(), &goqueue.Envelope{ID: "msg-preflight"}), 1)

	require.NoError(t, err)
	assert.Equal(t, 3, healthzCalls)
	assert.Equal(t, 1, posts)
	assert.Equal(t, []time.Duration{15 * time.Second, 30 * time.Second}, delays)
	assert.Equal(t, 1, repo.inserted)
	text := logs.String()
	assert.Contains(t, text, "sitespeed service preflight")
	assert.Contains(t, text, "status=503")
	assert.NotContains(t, text, "sitespeed measurement failed")
	assert.NotContains(t, text, shopURL)
	assert.NotContains(t, text, "secret upstream body")
	assert.NotContains(t, text, apiKey)
}

func TestPreflight503ExhaustsWithoutAnalysis(t *testing.T) {
	const shopURL = "https://shop.example/private-path"
	var healthzCalls int
	var posts int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			healthzCalls++
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("secret upstream body"))
			return
		}
		posts++
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 4, Url: shopURL}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "api-key-secret", SitespeedPrefix: "prod-"})
	svc.sleep = func(context.Context, time.Duration) error { return nil }

	logs := captureLogs(t)
	ctx, span := testSpan(t, "SitespeedScrape process")
	err := svc.Scrape(ctx, 4)
	span.End()

	require.Error(t, err)
	assert.Equal(t, upstreamMaxAttempts, healthzCalls)
	assert.Zero(t, posts)
	assert.Zero(t, repo.inserted)
	assert.True(t, goqueue.IsUnrecoverable(err))
	assert.ErrorIs(t, err, errUpstreamExhausted)
	assert.NotErrorIs(t, err, ErrInvalidURL)
	assert.Contains(t, err.Error(), "HTTP 503")
	assert.NotContains(t, err.Error(), shopURL)
	text := logs.String()
	assert.Contains(t, text, "sitespeed measurement failed")
	assert.Contains(t, text, "status=503")
	assert.Contains(t, text, "preflight=true")
	assert.Contains(t, text, "recordId=prod-environment-4")
	assert.NotContains(t, text, shopURL)
	assert.NotContains(t, text, "secret upstream body")
	attrs := spanAttributes(span.(sdktrace.ReadOnlySpan))
	assert.Equal(t, int64(http.StatusServiceUnavailable), attrs["sitespeed.upstream.status"].AsInt64())
	assert.True(t, attrs["sitespeed.preflight"].AsBool())
}

func TestMissingHealthzStillRunsAnalysis(t *testing.T) {
	var healthzCalls int
	var posts int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			healthzCalls++
			http.NotFound(w, r)
			return
		}
		posts++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ttfb":10}`))
	}))
	defer upstream.Close()

	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 1, Url: "https://shop.example/private-path"}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "secret"})
	err := svc.Scrape(context.Background(), 1)

	require.NoError(t, err)
	assert.Equal(t, 1, healthzCalls)
	assert.Equal(t, 1, posts)
	assert.Equal(t, 1, repo.inserted)
}

func TestDeadlineAfterUpstreamFailureIsTerminal(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer upstream.Close()

	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 1, Url: "https://shop.example/private-path"}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "api-key-secret"})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := svc.Scrape(ctx, 1)

	require.Error(t, err)
	assert.True(t, goqueue.IsUnrecoverable(err))
	assert.ErrorIs(t, err, errUpstreamExhausted)
	assert.Zero(t, repo.inserted)
}

func TestDeadlineSkipsAnotherSlowAnalysis(t *testing.T) {
	const shopURL = "https://shop.example/private-path"
	var posts int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveHealthz(w, r) {
			return
		}
		posts++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("secret upstream body"))
	}))
	defer upstream.Close()

	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 3, Url: shopURL}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "api-key-secret", SitespeedPrefix: "prod-"})
	svc.sleep = func(context.Context, time.Duration) error { return nil }

	// Shorter than a full analysis timeout, long enough for one fast 500.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	logs := captureLogs(t)
	err := svc.Scrape(ctx, 3)

	require.Error(t, err)
	assert.Equal(t, 1, posts)
	assert.True(t, goqueue.IsUnrecoverable(err))
	assert.ErrorIs(t, err, errUpstreamExhausted)
	assert.NotErrorIs(t, err, context.DeadlineExceeded)
	assert.Contains(t, err.Error(), "after 1 attempts")
	text := logs.String()
	assert.Contains(t, text, "sitespeed measurement failed")
	assert.Contains(t, text, "attempts=1")
	assert.Contains(t, text, "preflight=false")
	assert.NotContains(t, text, shopURL)
	assert.NotContains(t, text, "secret upstream body")
	assert.Zero(t, repo.inserted)
}

func TestDeadlineSkipsAnotherPreflight(t *testing.T) {
	var healthzCalls int
	var posts int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			healthzCalls++
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		posts++
	}))
	defer upstream.Close()

	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 5, Url: "https://shop.example/private-path"}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "api-key-secret", SitespeedPrefix: "prod-"})
	svc.sleep = func(context.Context, time.Duration) error { return nil }

	// Less than the next health-check timeout once the first 503 has returned.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	logs := captureLogs(t)
	err := svc.Scrape(ctx, 5)

	require.Error(t, err)
	assert.Equal(t, 1, healthzCalls)
	assert.Zero(t, posts)
	assert.True(t, goqueue.IsUnrecoverable(err))
	assert.ErrorIs(t, err, errUpstreamExhausted)
	assert.Contains(t, logs.String(), "preflight=true")
	assert.Contains(t, logs.String(), "sitespeed measurement failed")
	assert.Zero(t, repo.inserted)
}

func TestRetryableStatusAfterUpstreamFailureStaysRetryable(t *testing.T) {
	var posts int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveHealthz(w, r) {
			return
		}
		posts++
		if posts == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer upstream.Close()

	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 1, Url: "https://shop.example/private-path"}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "api-key-secret"})
	svc.sleep = func(context.Context, time.Duration) error { return nil }

	err := svc.Scrape(context.Background(), 1)

	require.Error(t, err)
	assert.Equal(t, 2, posts)
	assert.False(t, goqueue.IsUnrecoverable(err))
	assert.NotErrorIs(t, err, errUpstreamExhausted)
	assert.Contains(t, err.Error(), "HTTP 429")
	assert.Zero(t, repo.inserted)
}

func TestTransportErrorAfterHTTP500EndsMeasurement(t *testing.T) {
	const shopURL = "https://shop.example/private-path"
	var healthz int
	var posts int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			healthz++
			if healthz > 1 {
				conn, _, err := w.(http.Hijacker).Hijack()
				require.NoError(t, err)
				_ = conn.Close()
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		posts++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("secret upstream body"))
	}))
	defer upstream.Close()

	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 8, Url: shopURL}}}
	svc := NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "api-key-secret", SitespeedPrefix: "prod-"})
	svc.sleep = func(context.Context, time.Duration) error { return nil }

	logs := captureLogs(t)
	err := svc.Scrape(context.Background(), 8)

	require.Error(t, err)
	assert.Equal(t, 1, posts)
	assert.GreaterOrEqual(t, healthz, 2)
	assert.True(t, goqueue.IsUnrecoverable(err))
	assert.ErrorIs(t, err, errUpstreamExhausted)
	assert.Contains(t, err.Error(), "after 1 attempts")
	assert.NotContains(t, err.Error(), shopURL)
	text := logs.String()
	assert.Contains(t, text, "sitespeed measurement failed")
	assert.Contains(t, text, "status=500")
	assert.NotContains(t, text, shopURL)
	assert.NotContains(t, text, "secret upstream body")
	assert.Zero(t, repo.inserted)
}

func serveHealthz(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/healthz" {
		return false
	}
	w.WriteHeader(http.StatusOK)
	return true
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buf
}

func testSpan(t *testing.T, name string) (context.Context, trace.Span) {
	t.Helper()
	tracer := sdktrace.NewTracerProvider().Tracer("test")
	ctx, span := tracer.Start(t.Context(), name)
	return ctx, span
}

func spanAttributes(span sdktrace.ReadOnlySpan) map[string]attribute.Value {
	out := make(map[string]attribute.Value, len(span.Attributes()))
	for _, attr := range span.Attributes() {
		out[string(attr.Key)] = attr.Value
	}
	return out
}
