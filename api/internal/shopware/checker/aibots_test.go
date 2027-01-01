package checker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runAIBotsCheck(t *testing.T, handler http.HandlerFunc) Result {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	output := NewOutput(nil)
	checkAIBots(context.Background(), Input{URL: server.URL, WebClient: server.Client()}, output)
	return output.Result()
}

func TestCheckAIBots_HosterBlocksSomeBots(t *testing.T) {
	result := runAIBotsCheck(t, func(w http.ResponseWriter, r *http.Request) {
		ua := r.Header.Get("User-Agent")
		if strings.Contains(ua, "GPTBot") || strings.Contains(ua, "ClaudeBot") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte("storefront"))
	})

	require.Len(t, result.Checks, 1)
	check := result.Checks[0]
	assert.Equal(t, aiBotsCheckID, check.ID)
	assert.Equal(t, StatusYellow, check.Level)
	assert.Equal(t, "check.aibots.blocked", check.MessageKey)
	assert.Equal(t, "GPTBot (HTTP 403), ClaudeBot (HTTP 403)", check.MessageParams["bots"])
	assert.Equal(t, SourceHosting, check.Source)
}

func TestCheckAIBots_AllAllowed(t *testing.T) {
	result := runAIBotsCheck(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("storefront"))
	})

	require.Len(t, result.Checks, 1)
	assert.Equal(t, StatusGreen, result.Checks[0].Level)
	assert.Equal(t, "check.aibots.allowed", result.Checks[0].MessageKey)
}

func TestCheckAIBots_ShopRefusesBrowsersToo(t *testing.T) {
	result := runAIBotsCheck(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})

	assert.Empty(t, result.Checks)
	assert.Contains(t, result.Unavailable, UnavailableSource{Source: SourceHosting, IDPrefix: prefixAIBots})
}

func TestCheckAIBots_ServerErrorForBotIsUnavailable(t *testing.T) {
	result := runAIBotsCheck(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("User-Agent"), "PerplexityBot") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte("storefront"))
	})

	assert.Empty(t, result.Checks)
	assert.Contains(t, result.Unavailable, UnavailableSource{Source: SourceHosting, IDPrefix: prefixAIBots})
}

func TestCheckAIBots_SkipsWithoutClient(t *testing.T) {
	output := NewOutput(nil)
	checkAIBots(context.Background(), Input{URL: "https://shop.example"}, output)
	assert.Empty(t, output.Result().Checks)
	assert.Empty(t, output.Result().Unavailable)
}

func TestCheckAIBots_SkipKeepsLastResult(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	output := NewOutput(nil)
	checkAIBots(context.Background(), Input{URL: server.URL, WebClient: server.Client(), SkipAIBots: true}, output)
	result := output.Result()

	assert.False(t, called)
	assert.Empty(t, result.Checks)
	assert.Contains(t, result.Unavailable, AIBotChecks)
}
