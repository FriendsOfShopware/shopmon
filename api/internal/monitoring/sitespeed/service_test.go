package sitespeed

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/friendsofshopware/shopmon/api/internal/config"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/jackc/pgx/v5"
	goqueue "github.com/shyim/go-queue"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type repositoryStub struct {
	environments []queries.GetEnvironmentsWithSitespeedEnabledRow
	err          error
	inserted     int
	uptime       string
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
func (r *repositoryStub) GetEnvironmentUptime(_ context.Context, id int32) (queries.EnvironmentUptime, error) {
	if r.uptime == "" {
		return queries.EnvironmentUptime{}, pgx.ErrNoRows
	}
	return queries.EnvironmentUptime{EnvironmentID: id, Status: r.uptime}, nil
}

func TestSitespeedSkipsShopsThatAreDown(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"ttfb":123}`))
	}))
	defer upstream.Close()
	cfg := &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "secret", UptimeEnabled: true}
	envs := []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 1, Url: "https://example.com"}}

	repo := &repositoryStub{environments: envs, uptime: "down"}
	require.NoError(t, NewService(repo, cfg).Scrape(context.Background(), 1))
	assert.Zero(t, calls)
	assert.Zero(t, repo.inserted)

	repo = &repositoryStub{environments: envs, uptime: "up"}
	require.NoError(t, NewService(repo, cfg).Scrape(context.Background(), 1))
	assert.Equal(t, 1, calls)
	assert.Equal(t, 1, repo.inserted)

	// With the uptime loop off, a row left at "down" no longer counts.
	cfg.UptimeEnabled = false
	repo = &repositoryStub{environments: envs, uptime: "down"}
	require.NoError(t, NewService(repo, cfg).Scrape(context.Background(), 1))
	assert.Equal(t, 2, calls)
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
			err := svc.Scrape(context.Background(), 1)
			if status == 200 {
				require.NoError(t, err)
				assert.Equal(t, 1, repo.inserted)
			} else {
				require.Error(t, err)
				assert.NotContains(t, err.Error(), "secret")
				assert.Equal(t, status < 500 && status != 408 && status != 429, goqueue.IsUnrecoverable(err))
				assert.Zero(t, repo.inserted)
			}
			assert.Equal(t, 1, calls)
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

func TestSameSite(t *testing.T) {
	shop := "https://www.shop.de"
	for value, want := range map[string]bool{
		"https://www.shop.de/checkout":  true,
		"https://shop.de/":              true,
		"https://cdn.shop.de/landing":   true,
		"https://WWW.SHOP.DE/":          true,
		"https://shop.at/":              false,
		"https://attacker.example.com/": false,
		"https://shop.de.evil.com/":     false,
		"http://169.254.169.254/":       false,
		"not a url":                     false,
	} {
		assert.Equal(t, want, SameSite(value, shop), value)
	}
	// Single-label and IP shop hosts only match themselves.
	assert.True(t, SameSite("http://localhost:3889/p", "http://localhost:3889"))
	assert.False(t, SameSite("http://other/", "http://localhost:3889"))
	assert.True(t, SameSite("http://10.0.0.5/p", "http://10.0.0.5"))
	assert.False(t, SameSite("http://10.0.0.6/", "http://10.0.0.5"))

	require.NoError(t, RestrictToShop([]string{"https://shop.de/a"}, shop, nil))
	err := RestrictToShop([]string{"https://shop.de/a", "https://attacker.example.com"}, shop, nil)
	require.ErrorIs(t, err, ErrURLOutsideShop)
	assert.Contains(t, err.Error(), "entry 2")
}

func TestSitespeedSkipsStoredURLsOutsideTheShop(t *testing.T) {
	var sent []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			URLs []string `json:"urls"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		sent = body.URLs
		_, _ = w.Write([]byte(`{"ttfb":1}`))
	}))
	defer upstream.Close()
	raw := json.RawMessage(`["https://example.com/a","https://attacker.example.net/b"]`)
	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{ID: 1, Url: "https://example.com", SitespeedUrls: raw}}}

	require.NoError(t, NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "secret"}).Scrape(context.Background(), 1))

	assert.Equal(t, []string{"https://example.com/a"}, sent)
}

func TestRestrictToShopAllowsStorefrontDomains(t *testing.T) {
	domains := []string{"https://www.shop.at", "https://shop.ch/fr"}

	require.NoError(t, RestrictToShop([]string{"https://shop.de/", "https://www.shop.at/sale", "https://shop.ch/de"}, "https://shop.de", domains))
	err := RestrictToShop([]string{"https://shop.fr/"}, "https://shop.de", domains)
	require.ErrorIs(t, err, ErrURLOutsideShop)
	assert.Contains(t, err.Error(), "Add the domain to a sales channel")
	assert.NotContains(t, err.Error(), "sales_channel_domain:read")

	// Without any stored domains the message also points at the permission.
	err = RestrictToShop([]string{"https://shop.fr/"}, "https://shop.de", nil)
	require.ErrorIs(t, err, ErrURLOutsideShop)
	assert.Contains(t, err.Error(), "sales_channel_domain:read")
	assert.NotContains(t, err.Error(), "shop.fr")
}

func TestSitespeedKeepsStoredURLsOnStorefrontDomains(t *testing.T) {
	var sent []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			URLs []string `json:"urls"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		sent = body.URLs
		_, _ = w.Write([]byte(`{"ttfb":1}`))
	}))
	defer upstream.Close()
	repo := &repositoryStub{environments: []queries.GetEnvironmentsWithSitespeedEnabledRow{{
		ID: 1, Url: "https://example.com",
		SitespeedUrls:       json.RawMessage(`["https://example.at/a","https://attacker.example.net/b"]`),
		SalesChannelDomains: json.RawMessage(`["https://www.example.at"]`),
	}}}

	require.NoError(t, NewService(repo, &config.Config{SitespeedEndpoint: upstream.URL, SitespeedAPIKey: "secret"}).Scrape(context.Background(), 1))

	assert.Equal(t, []string{"https://example.at/a"}, sent)
}
