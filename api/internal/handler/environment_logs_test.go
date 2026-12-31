package handler_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
)

type logsFixture struct {
	env           *testutil.TestEnv
	environmentID int
	owner         string
	member        string
	outsider      string
	shopCalls     int
}

// newLogsFixture seeds an environment whose shop answers log requests with
// respond. Token requests always succeed.
func newLogsFixture(t *testing.T, respond http.HandlerFunc) *logsFixture {
	t.Helper()
	f := &logsFixture{}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/oauth/token", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"mock-token","expires_in":600}`))
	})
	mux.HandleFunc("/api/_action/frosh-tools/logs/", func(w http.ResponseWriter, r *http.Request) {
		f.shopCalls++
		respond(w, r)
	})
	shop := httptest.NewServer(mux)
	t.Cleanup(shop.Close)

	f.env = testutil.Setup(t)
	f.owner = f.env.SeedUser(t, "owner-1", "Owner", "owner@example.com", "user")
	f.member = f.env.SeedUser(t, "member-1", "Member", "member@example.com", "user")
	f.outsider = f.env.SeedUser(t, "other-1", "Other", "other@example.com", "user")
	f.env.SeedOrganization(t, "org-1", "Test Org", "test-org", "owner-1")
	f.env.SeedMember(t, "org-1", "member-1", "member")
	shopID := f.env.SeedShop(t, "org-1", "Shop")
	f.environmentID = f.env.SeedEnvironment(t, "org-1", shopID, "Production", shop.URL)
	encryptEnvironmentSecret(t, f.env, f.environmentID, "test-secret")
	return f
}

func (f *logsFixture) get(t *testing.T, token, path string) (*http.Response, []byte) {
	t.Helper()
	req := testutil.NewRequest(t, "GET", fmt.Sprintf("%s/api/environments/%d/logs%s", f.env.Server.URL, f.environmentID, path), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, body
}

func respondWith(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestEnvironmentLogs(t *testing.T) {
	f := newLogsFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/_action/frosh-tools/logs/files" {
			_, _ = w.Write([]byte(`[{"name":"prod.log"}]`))
			return
		}
		assert.Equal(t, "prod.log", r.URL.Query().Get("file"))
		assert.Equal(t, "5", r.URL.Query().Get("offset"))
		assert.Equal(t, "2", r.URL.Query().Get("limit"))
		_, _ = w.Write([]byte(`[
			{"date":"2026-12-31T10:00:00+00:00","channel":"app","level":"ERROR","message":" Boom {\"code\":1} []"},
			{"date":"unknown","channel":"unknown","level":"unknown","message":"older"}
		]`))
	})

	resp, body := f.get(t, f.owner, "")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
	var files api.EnvironmentLogFiles
	require.NoError(t, json.Unmarshal(body, &files))
	assert.Equal(t, "available", files.Status)
	assert.Equal(t, []string{"prod.log"}, files.Files)

	resp, body = f.get(t, f.owner, "/entries?file=prod.log&offset=5&limit=1")
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
	var page api.EnvironmentLogEntries
	require.NoError(t, json.Unmarshal(body, &page))
	require.Len(t, page.Entries, 1)
	assert.Equal(t, "Boom", page.Entries[0].Message)
	assert.JSONEq(t, `{"code":1}`, *page.Entries[0].Context)
	assert.True(t, page.HasMore)
	assert.Equal(t, 6, page.NextOffset)
}

func TestEnvironmentLogs_OnlyManagersReachTheShop(t *testing.T) {
	f := newLogsFixture(t, respondWith(http.StatusOK, `[]`))
	for _, token := range []string{f.member, f.outsider} {
		for _, path := range []string{"", "/entries?file=prod.log"} {
			resp, _ := f.get(t, token, path)
			assert.Equal(t, http.StatusForbidden, resp.StatusCode)
		}
	}
	assert.Zero(t, f.shopCalls)
}

func TestEnvironmentLogs_RejectsBadPaging(t *testing.T) {
	f := newLogsFixture(t, respondWith(http.StatusOK, `[]`))
	for _, query := range []string{"file=", "file=a&limit=0", "file=a&limit=201", "file=a&offset=-1", "file=a&offset=1000001"} {
		resp, _ := f.get(t, f.owner, "/entries?"+query)
		assert.Equal(t, http.StatusBadRequest, resp.StatusCode, query)
	}
	assert.Zero(t, f.shopCalls)
}

func TestEnvironmentLogs_ShopCannotServe(t *testing.T) {
	t.Run("no FroshTools", func(t *testing.T) {
		f := newLogsFixture(t, respondWith(http.StatusNotFound, `{}`))
		resp, body := f.get(t, f.owner, "")
		require.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Contains(t, string(body), `"status":"unsupported"`)
	})
	t.Run("missing privilege", func(t *testing.T) {
		f := newLogsFixture(t, respondWith(http.StatusForbidden,
			`{"errors":[{"code":"FRAMEWORK__MISSING_PRIVILEGE_ERROR","detail":"{\"message\":\"Missing privilege\",\"missingPrivileges\":[\"frosh_tools_logs:read\"]}"}]}`))
		resp, body := f.get(t, f.owner, "")
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var files api.EnvironmentLogFiles
		require.NoError(t, json.Unmarshal(body, &files))
		assert.Equal(t, "missing_privilege", files.Status)
		assert.Equal(t, []string{"frosh_tools_logs:read"}, files.MissingPrivileges)
	})
	t.Run("rotated file", func(t *testing.T) {
		f := newLogsFixture(t, respondWith(http.StatusBadRequest, `{"errors":[]}`))
		resp, _ := f.get(t, f.owner, "/entries?file=gone.log")
		assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	})
	t.Run("shop error does not leak its body", func(t *testing.T) {
		f := newLogsFixture(t, respondWith(http.StatusInternalServerError, `secret-detail`))
		resp, body := f.get(t, f.owner, "")
		assert.Equal(t, http.StatusBadGateway, resp.StatusCode)
		assert.NotContains(t, string(body), "secret-detail")
	})
}
