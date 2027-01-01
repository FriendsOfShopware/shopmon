package handler_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func uptimeRequest(t *testing.T, method, url, token string, body any) *http.Response {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := testutil.NewRequest(t, method, url, reader)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func getUptimeHistory(t *testing.T, serverURL, token string, environmentID int) api.EnvironmentUptimeHistory {
	t.Helper()
	resp := uptimeRequest(t, http.MethodGet, fmt.Sprintf("%s/api/environments/%d/uptime", serverURL, environmentID), token, nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var history api.EnvironmentUptimeHistory
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&history))
	return history
}

func TestUptimeSettingsAndMaintenance(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")
	shopID := env.SeedShop(t, "org-1", "Test Shop")
	environmentID := env.SeedEnvironment(t, "org-1", shopID, "Production", "https://env.example.com")
	base := fmt.Sprintf("%s/api/environments/%d", env.Server.URL, environmentID)

	history := getUptimeHistory(t, env.Server.URL, token, environmentID)
	assert.Nil(t, history.IntervalSeconds)
	assert.Equal(t, 300, history.DefaultIntervalSeconds)
	assert.Equal(t, []int{60, 120, 300, 600}, history.IntervalChoices)
	assert.Empty(t, history.Maintenance)

	resp := uptimeRequest(t, http.MethodPut, base+"/uptime-settings", token, map[string]any{"intervalSeconds": 45})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	resp = uptimeRequest(t, http.MethodPut, base+"/uptime-settings", token, map[string]any{"intervalSeconds": 60})
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	history = getUptimeHistory(t, env.Server.URL, token, environmentID)
	require.NotNil(t, history.IntervalSeconds)
	assert.Equal(t, 60, *history.IntervalSeconds)

	resp = uptimeRequest(t, http.MethodPut, base+"/uptime-settings", token, map[string]any{"intervalSeconds": nil})
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	assert.Nil(t, getUptimeHistory(t, env.Server.URL, token, environmentID).IntervalSeconds)

	now := time.Now().UTC()
	resp = uptimeRequest(t, http.MethodPost, base+"/uptime-maintenance", token, map[string]any{
		"startsAt": now.Add(2 * time.Hour), "endsAt": now.Add(time.Hour),
	})
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)

	resp = uptimeRequest(t, http.MethodPost, base+"/uptime-maintenance", token, map[string]any{
		"startsAt": now.Add(-time.Minute), "endsAt": now.Add(time.Hour), "reason": "Shopware update",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var created api.UptimeMaintenanceCreated
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&created))

	history = getUptimeHistory(t, env.Server.URL, token, environmentID)
	require.Len(t, history.Maintenance, 1)
	assert.True(t, history.InMaintenance)
	assert.Equal(t, "Shopware update", *history.Maintenance[0].Reason)
	assert.Equal(t, "Test User", *history.Maintenance[0].CreatedByName)

	resp = uptimeRequest(t, http.MethodDelete, fmt.Sprintf("%s/uptime-maintenance/%d", base, created.Id+100), token, nil)
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	resp = uptimeRequest(t, http.MethodDelete, fmt.Sprintf("%s/uptime-maintenance/%d", base, created.Id), token, nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	assert.Empty(t, getUptimeHistory(t, env.Server.URL, token, environmentID).Maintenance)
}

func TestUptimeSettingsNeedMembership(t *testing.T) {
	env := testutil.Setup(t)
	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	outsider := env.SeedUser(t, "user-2", "Outsider", "outsider@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")
	shopID := env.SeedShop(t, "org-1", "Test Shop")
	environmentID := env.SeedEnvironment(t, "org-1", shopID, "Production", "https://env.example.com")
	base := fmt.Sprintf("%s/api/environments/%d", env.Server.URL, environmentID)

	resp := uptimeRequest(t, http.MethodPut, base+"/uptime-settings", outsider, map[string]any{"intervalSeconds": 60})
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	now := time.Now().UTC()
	resp = uptimeRequest(t, http.MethodPost, base+"/uptime-maintenance", outsider, map[string]any{
		"startsAt": now, "endsAt": now.Add(time.Hour),
	})
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	resp = uptimeRequest(t, http.MethodGet, base+"/uptime", outsider, nil)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
}

func TestUptimeMaintenanceLimitHoldsUnderParallelRequests(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")
	shopID := env.SeedShop(t, "org-1", "Test Shop")
	environmentID := env.SeedEnvironment(t, "org-1", shopID, "Production", "https://env.example.com")
	url := fmt.Sprintf("%s/api/environments/%d/uptime-maintenance", env.Server.URL, environmentID)

	start := time.Now().UTC().Add(time.Hour).Truncate(time.Minute)
	const requests = 30
	codes := make(chan int, requests)
	var wg sync.WaitGroup
	for i := range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body, err := json.Marshal(map[string]any{
				"startsAt": start.Add(time.Duration(i) * 2 * time.Hour),
				"endsAt":   start.Add(time.Duration(i)*2*time.Hour + time.Hour),
			})
			if !assert.NoError(t, err) {
				codes <- 0
				return
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewReader(body))
			if !assert.NoError(t, err) {
				codes <- 0
				return
			}
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				codes <- 0
				return
			}
			_ = resp.Body.Close()
			codes <- resp.StatusCode
		}()
	}
	wg.Wait()
	close(codes)
	created := 0
	for code := range codes {
		if code == http.StatusCreated {
			created++
		}
	}
	assert.Equal(t, 20, created)
	assert.Len(t, getUptimeHistory(t, env.Server.URL, token, environmentID).Maintenance, 20)
}
