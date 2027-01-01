package postgres

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/uptime"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
)

type recordingDispatcher struct {
	events []notify.Event
}

func (d *recordingDispatcher) Dispatch(_ context.Context, ev notify.Event, _ []notify.Recipient) notify.DispatchResult {
	d.events = append(d.events, ev)
	return notify.DispatchResult{}
}

func TestAlerterSendsOneEventPerTransition(t *testing.T) {
	_, pool, ids := setup(t, 1)
	env := ids[0]
	dispatcher := &recordingDispatcher{}
	alerter := NewAlerter(queries.New(pool), dispatcher)
	ctx := context.Background()

	alerter.Down(ctx, env, uptime.Result{Err: "timeout"}, now)
	since := now.Add(-42 * time.Minute)
	alerter.Recovered(ctx, env, &since, now)

	require.Len(t, dispatcher.events, 2)
	down, up := dispatcher.events[0], dispatcher.events[1]

	assert.Equal(t, notify.EventUptimeDown, down.Type)
	assert.Equal(t, notify.LevelError, down.Level)
	assert.Equal(t, "org-1", down.OrgID)
	assert.Equal(t, notify.ScopeEnvironment, down.ScopeType)
	assert.Equal(t, "S · E", down.Params["name"])
	assert.Equal(t, "timeout", down.Params["reason"])
	assert.Equal(t, "account.environments.detail", down.Link.Name)

	assert.Equal(t, notify.EventUptimeRecovered, up.Type)
	assert.Equal(t, 42, up.Params["minutes"])
	assert.NotEqual(t, down.DedupKey, up.DedupKey)
}

func TestAlerterSkipsDeletedEnvironments(t *testing.T) {
	_, pool, _ := setup(t, 0)
	dispatcher := &recordingDispatcher{}
	NewAlerter(queries.New(pool), dispatcher).Down(context.Background(), 999, uptime.Result{Err: "timeout"}, now)
	assert.Empty(t, dispatcher.events)
}

// With the real dispatcher a subscribed member gets translated in-app
// notifications for both transitions.
func TestAlerterDeliversInApp(t *testing.T) {
	_, pool, ids := setup(t, 1)
	env := ids[0]
	ctx := context.Background()
	_, err := pool.Exec(ctx, `INSERT INTO "user" (id, name, email, created_at, updated_at, locale)
		VALUES ('user-1', 'Sam', 'sam@example.test', NOW(), NOW(), 'de')`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO member (id, organization_id, user_id, created_at) VALUES ('m-1', 'org-1', 'user-1', NOW())`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO notification_preference (user_id, scope_type, scope_id, enabled)
		VALUES ('user-1', 'environment', $1, true)`, strconv.Itoa(int(env)))
	require.NoError(t, err)

	q := queries.New(pool)
	alerter := NewAlerter(q, notify.NewDispatcher(q, nil, notify.DestinationConfig{}))
	alerter.Down(ctx, env, uptime.Result{Err: "timeout"}, now)
	since := now.Add(-10 * time.Minute)
	alerter.Recovered(ctx, env, &since, now.Add(time.Minute))

	rows, err := pool.Query(ctx, `SELECT level, title, message FROM user_notification WHERE user_id = 'user-1' ORDER BY id`)
	require.NoError(t, err)
	defer rows.Close()
	var got [][3]string
	for rows.Next() {
		var r [3]string
		require.NoError(t, rows.Scan(&r[0], &r[1], &r[2]))
		got = append(got, r)
	}
	require.NoError(t, rows.Err())
	require.Len(t, got, 2)
	assert.Equal(t, "error", got[0][0])
	assert.Equal(t, "Umgebung: S · E ist nicht erreichbar", got[0][1])
	assert.Contains(t, got[0][2], "(timeout)")
	assert.Equal(t, "Umgebung: S · E ist wieder erreichbar", got[1][1])
	assert.Contains(t, got[1][2], "11 Minuten")
}
