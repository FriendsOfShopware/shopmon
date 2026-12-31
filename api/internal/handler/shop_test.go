package handler_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListShops(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")
	env.SeedShop(t, "org-1", "Shop A")
	env.SeedShop(t, "org-1", "Shop B")

	req := testutil.NewRequest(t, "GET", env.Server.URL+"/api/organizations/org-1/shops", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusOK, resp.StatusCode)

	var shops []api.Shop
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&shops))
	assert.Len(t, shops, 2)
}

func TestListShops_NotMember(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	// Create org without user-1 as member
	_, err := env.Pool.Exec(t.Context(), `INSERT INTO organization (id, name, slug, created_at) VALUES ('org-other', 'Other Org', 'other-org', NOW())`)
	require.NoError(t, err)

	req := testutil.NewRequest(t, "GET", env.Server.URL+"/api/organizations/org-other/shops", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
}

func TestCreateShop(t *testing.T) {
	// Mock Shopware API server
	mockShopware := testutil.NewMockShopwareServer(t)
	defer mockShopware.Close()

	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")

	body, _ := json.Marshal(api.CreateShopRequest{
		Name:            "New Shop",
		Description:     new("A test shop"),
		EnvironmentName: "Production",
		EnvironmentUrl:  mockShopware.URL,
		ClientId:        "test-client-id",
		ClientSecret:    "test-client-secret",
	})

	req := testutil.NewRequest(t, "POST", env.Server.URL+"/api/organizations/org-1/shops", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusCreated, resp.StatusCode)

	var result api.Shop
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&result))
	require.NotZero(t, result.Id)
	require.NotNil(t, result.DefaultEnvironmentId)

	var environmentToken string
	err = env.Pool.QueryRow(t.Context(), `SELECT environment_token FROM environment WHERE id = $1`, *result.DefaultEnvironmentId).Scan(&environmentToken)
	require.NoError(t, err)
	assert.Regexp(t, `^[0-9a-f]{64}$`, environmentToken)

	detailReq := testutil.NewRequest(t, http.MethodGet, fmt.Sprintf("%s/api/environments/%d", env.Server.URL, *result.DefaultEnvironmentId), nil)
	detailReq.Header.Set("Authorization", "Bearer "+token)
	detailResp, err := http.DefaultClient.Do(detailReq)
	require.NoError(t, err)
	defer func() { _ = detailResp.Body.Close() }()
	require.Equal(t, http.StatusOK, detailResp.StatusCode)

	var detail api.EnvironmentDetail
	require.NoError(t, json.NewDecoder(detailResp.Body).Decode(&detail))
	assert.Equal(t, environmentToken, detail.EnvironmentToken)
}

func TestUpdateShop(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")
	shopID := env.SeedShop(t, "org-1", "Old Name")

	newName := "Updated Name"
	body, _ := json.Marshal(api.UpdateShopRequest{
		Name: &newName,
	})

	req := testutil.NewRequest(t, "PATCH", fmt.Sprintf("%s/api/organizations/org-1/shops/%d", env.Server.URL, shopID), bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
}

func TestDeleteShop(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")
	shopID := env.SeedShop(t, "org-1", "To Delete")

	req := testutil.NewRequest(t, "DELETE", fmt.Sprintf("%s/api/organizations/org-1/shops/%d", env.Server.URL, shopID), nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusNoContent, resp.StatusCode)

	// Verify it's gone
	req = testutil.NewRequest(t, "GET", env.Server.URL+"/api/organizations/org-1/shops", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	var shops []api.Shop
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&shops))
	assert.Empty(t, shops)
}

func TestDeleteShop_WithEnvironments_Fails(t *testing.T) {
	env := testutil.Setup(t)
	token := env.SeedUser(t, "user-1", "Test User", "test@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")
	shopID := env.SeedShop(t, "org-1", "Has Environments")
	env.SeedEnvironment(t, "org-1", shopID, "Environment", "https://env.example.com")

	req := testutil.NewRequest(t, "DELETE", fmt.Sprintf("%s/api/organizations/org-1/shops/%d", env.Server.URL, shopID), nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, http.StatusConflict, resp.StatusCode)
}

func TestDeleteShop_MemberIsRefused(t *testing.T) {
	env := testutil.Setup(t)
	env.SeedUser(t, "owner-1", "Owner", "owner@example.com", "user")
	memberToken := env.SeedUser(t, "member-1", "Member", "member@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "owner-1")
	env.SeedMember(t, "org-1", "member-1", "member")
	adminToken := env.SeedUser(t, "admin-1", "Admin", "admin@example.com", "user")
	env.SeedMember(t, "org-1", "admin-1", "admin")
	shopID := env.SeedShop(t, "org-1", "Keep")
	path := fmt.Sprintf("%s/api/organizations/org-1/shops/%d", env.Server.URL, shopID)

	req := testutil.NewRequest(t, "DELETE", path, nil)
	req.Header.Set("Authorization", "Bearer "+memberToken)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)

	req = testutil.NewRequest(t, "DELETE", path, nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
}
