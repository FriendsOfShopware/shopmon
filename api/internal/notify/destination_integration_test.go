package notify_test

import (
	"context"
	"strconv"
	"testing"

	"github.com/friendsofshopware/shopmon/api/internal/crypto"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The webhook lookups are SQL joins (environment -> shop, organization), so
// they are exercised against a real database rather than a fake store.
func TestDestinationDispatchResolvesOrganizationAndShopWebhooks(t *testing.T) {
	env := testutil.SetupDB(t)
	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")
	shopA := env.SeedShop(t, "org-1", "Shop A")
	shopB := env.SeedShop(t, "org-1", "Shop B")
	envA := env.SeedEnvironment(t, "org-1", shopA, "Production", "https://a.example.test")
	envB := env.SeedEnvironment(t, "org-1", shopB, "Production", "https://b.example.test")

	encrypt := func(url string) string {
		e, err := crypto.Encrypt(url, env.Cfg.AppSecret)
		require.NoError(t, err)
		return e
	}
	ctx := context.Background()
	_, errSave := env.Queries.CreateNotificationDestination(ctx, queries.CreateNotificationDestinationParams{ID: "org-destination", Name: "Organization", OrganizationID: "org-1", Dsn: encrypt("slack://default?webhook_url=https%3A%2F%2Fhooks.slack.com%2Fservices%2Forg")})
	require.NoError(t, errSave)
	_, errSaveShop := env.Queries.CreateNotificationDestination(ctx, queries.CreateNotificationDestinationParams{ID: "shop-destination", Name: "Shop", OrganizationID: "org-1", ShopID: int32(shopA), Dsn: encrypt("slack://default?webhook_url=https%3A%2F%2Fhooks.slack.com%2Fservices%2Fshop-a")})
	require.NoError(t, errSaveShop)

	poster := &testutil.DestinationRecorder{}
	d := notify.NewDispatcher(env.Queries, nil, notify.DestinationConfig{
		AppSecret: env.Cfg.AppSecret, FrontendURL: "https://shopmon.example.test", Poster: poster,
	})

	event := func(envID int) notify.Event {
		return notify.Event{
			Type:       notify.EventStatusDegraded,
			Level:      notify.LevelWarning,
			ScopeType:  notify.ScopeEnvironment,
			ScopeID:    strconv.Itoa(envID),
			OrgID:      "org-1",
			DedupKey:   "environment.change-status." + strconv.Itoa(envID),
			TitleKey:   "notification.statusDegraded.title",
			MessageKey: "notification.statusDegraded.message",
			Params:     map[string]any{"name": "Shop", "from": "green", "to": "red"},
		}
	}

	res := d.Dispatch(ctx, event(envA), nil)
	assert.Equal(t, 2, res.Delivered)
	require.Len(t, poster.Posts, 2)
	assert.Equal(t, "slack://default?webhook_url=https%3A%2F%2Fhooks.slack.com%2Fservices%2Forg", poster.Posts[0].DSN)
	assert.Equal(t, "slack://default?webhook_url=https%3A%2F%2Fhooks.slack.com%2Fservices%2Fshop-a", poster.Posts[1].DSN)

	// Shop B has no webhook of its own: only the organization channel.
	res = d.Dispatch(ctx, event(envB), nil)
	assert.Equal(t, 1, res.Delivered)
	require.Len(t, poster.Posts, 3)
	assert.Equal(t, "slack://default?webhook_url=https%3A%2F%2Fhooks.slack.com%2Fservices%2Forg", poster.Posts[2].DSN)

	// Preferences use the same inheritance rules in the real database path.
	require.NoError(t, env.Queries.UpsertDestinationNotificationPreference(ctx, queries.UpsertDestinationNotificationPreferenceParams{DestinationID: "org-destination", ScopeType: "global", EventType: string(notify.EventStatusDegraded), Enabled: false}))
	a := event(envA)
	a.DedupKey += "-preferences"
	res = d.Dispatch(ctx, a, nil)
	assert.Equal(t, 1, res.Delivered) // shop destination remains enabled
	b := event(envB)
	b.DedupKey += "-preferences"
	res = d.Dispatch(ctx, b, nil)
	assert.Zero(t, res.Delivered)
	require.NoError(t, env.Queries.UpsertDestinationNotificationPreference(ctx, queries.UpsertDestinationNotificationPreferenceParams{DestinationID: "org-destination", ScopeType: "environment", ScopeID: strconv.Itoa(envA), EventType: string(notify.EventStatusDegraded), Enabled: true}))
	res = d.Dispatch(ctx, a, nil)
	assert.Equal(t, 1, res.Delivered) // newly opted-in organization destination
	assert.Equal(t, 1, res.Skipped)   // already-delivered shop destination
	require.NoError(t, env.Queries.DeleteDestinationNotificationPreference(ctx, queries.DeleteDestinationNotificationPreferenceParams{DestinationID: "org-destination", ScopeType: "environment", ScopeID: strconv.Itoa(envA), EventType: string(notify.EventStatusDegraded)}))
	a.DedupKey += "-inherited"
	res = d.Dispatch(ctx, a, nil)
	assert.Equal(t, 1, res.Delivered) // restoring inheritance disables the org copy
}

// The failed post must release its row in the lock table, so a retry within
// the dedup window still reaches Destination.
func TestDestinationFailedPostReleasesLockInDatabase(t *testing.T) {
	env := testutil.SetupDB(t)
	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Test Org", "test-org", "user-1")

	ctx := context.Background()
	encrypted, err := crypto.Encrypt("slack://default?webhook_url=https%3A%2F%2Fhooks.slack.com%2Fservices%2Forg", env.Cfg.AppSecret)
	require.NoError(t, err)
	_, errSave := env.Queries.CreateNotificationDestination(ctx, queries.CreateNotificationDestinationParams{ID: "org-destination", Name: "Organization", OrganizationID: "org-1", Dsn: encrypted})
	require.NoError(t, errSave)

	poster := &testutil.DestinationRecorder{Err: assert.AnError}
	d := notify.NewDispatcher(env.Queries, nil, notify.DestinationConfig{AppSecret: env.Cfg.AppSecret, Poster: poster})
	ev := notify.Event{
		Type:       notify.EventAuthError,
		Level:      notify.LevelError,
		OrgID:      "org-1",
		DedupKey:   "environment.update-auth-error.1",
		TitleKey:   "notification.authError.title",
		MessageKey: "notification.authError.message",
	}

	res := d.Dispatch(ctx, ev, nil)
	require.Equal(t, 1, res.Failed)

	poster.Err = nil
	res = d.Dispatch(ctx, ev, nil)
	assert.Equal(t, 1, res.Delivered)
	assert.Len(t, poster.Posts, 1)
}
