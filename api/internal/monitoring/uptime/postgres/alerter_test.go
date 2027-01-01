package postgres

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/uptime"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
)

type recordingDispatcher struct {
	events    []notify.Event
	result    notify.DispatchResult
	failEmail bool
	failDest  bool
}

func (d *recordingDispatcher) DispatchToRecipients(_ context.Context, ev notify.Event, _ []notify.Recipient) notify.DispatchResult {
	d.events = append(d.events, ev)
	if d.failEmail && ev.OnlyChannel == notify.ChannelEmail {
		return notify.DispatchResult{Failed: 1}
	}
	return d.result
}

func (d *recordingDispatcher) DispatchToDestinations(_ context.Context, ev notify.Event) notify.DispatchResult {
	d.events = append(d.events, ev)
	if d.failDest {
		return notify.DispatchResult{Failed: 1}
	}
	return d.result
}

func TestAlerterSendsOneEventPerTransition(t *testing.T) {
	_, pool, ids := setup(t, 1)
	env := ids[0]
	openIncident(t, pool, ids[0])
	dispatcher := &recordingDispatcher{}
	alerter := NewAlerter(queries.New(pool), dispatcher)
	ctx := context.Background()

	assert.True(t, alerter.Send(ctx, env, uptime.Alert{Kind: uptime.AlertDown, IncidentID: 5, StartedAt: now, Reason: "timeout"}))
	resolved := now.Add(42 * time.Minute)
	assert.True(t, alerter.Send(ctx, env, uptime.Alert{Kind: uptime.AlertRecovered, IncidentID: 5, StartedAt: now, ResolvedAt: &resolved}))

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

func TestAlerterReportsFailedDelivery(t *testing.T) {
	_, pool, ids := setup(t, 1)
	openIncident(t, pool, ids[0])
	dispatcher := &recordingDispatcher{result: notify.DispatchResult{Delivered: 1, Failed: 1}}
	ok := NewAlerter(queries.New(pool), dispatcher).Send(context.Background(), ids[0],
		uptime.Alert{Kind: uptime.AlertDown, IncidentID: 5, StartedAt: now, Reason: "timeout"})
	assert.False(t, ok, "a failed channel leaves the alert owed")
}

func TestAlerterRetriesOnlyTheFailedChannel(t *testing.T) {
	_, pool, ids := setup(t, 1)
	env := ids[0]
	openIncident(t, pool, ids[0])
	ctx := context.Background()
	subscribe(t, pool, env)
	dispatcher := &recordingDispatcher{failEmail: true}
	alerter := NewAlerter(queries.New(pool), dispatcher)
	alert := uptime.Alert{Kind: uptime.AlertDown, IncidentID: 5, StartedAt: now, Reason: "timeout"}

	assert.False(t, alerter.Send(ctx, env, alert), "the mail failed")
	dispatcher.failEmail = false
	dispatcher.events = nil
	assert.True(t, alerter.Send(ctx, env, alert))

	var channels []notify.ChannelName
	for _, ev := range dispatcher.events {
		if ev.OnlyChannel != "" {
			channels = append(channels, ev.OnlyChannel)
		}
	}
	assert.Equal(t, []notify.ChannelName{notify.ChannelEmail}, channels, "the inbox alert is not sent again")
}

func TestAlerterSendsInboxBeforeFailingDestinations(t *testing.T) {
	_, pool, ids := setup(t, 1)
	env := ids[0]
	openIncident(t, pool, ids[0])
	ctx := context.Background()
	subscribe(t, pool, env)
	dispatcher := &recordingDispatcher{failDest: true}
	alert := uptime.Alert{Kind: uptime.AlertDown, IncidentID: 5, StartedAt: now, Reason: "timeout"}

	assert.False(t, NewAlerter(queries.New(pool), dispatcher).Send(ctx, env, alert))
	require.Len(t, dispatcher.events, 3)
	assert.Equal(t, notify.ChannelInApp, dispatcher.events[0].OnlyChannel)
	assert.Equal(t, notify.ChannelEmail, dispatcher.events[1].OnlyChannel)
	assert.Empty(t, dispatcher.events[2].OnlyChannel, "destinations last")
}

// openIncident adds the open incident 5 that the alerts in these tests name.
func openIncident(t *testing.T, pool *pgxpool.Pool, env int32) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `INSERT INTO environment_uptime_incident (id, environment_id, started_at) VALUES (5, $1, $2)`, env, now)
	require.NoError(t, err)
}

func TestAlerterDropsADownAlertOnceTheShopIsBack(t *testing.T) {
	_, pool, ids := setup(t, 1)
	env := ids[0]
	ctx := context.Background()
	subscribe(t, pool, env)
	_, err := pool.Exec(ctx, `INSERT INTO environment_uptime_incident (id, environment_id, started_at, resolved_at) VALUES (5, $1, $2, $3)`, env, now, now.Add(time.Minute))
	require.NoError(t, err)
	dispatcher := &recordingDispatcher{}

	ok := NewAlerter(queries.New(pool), dispatcher).Send(ctx, env, uptime.Alert{Kind: uptime.AlertDown, IncidentID: 5, StartedAt: now, Reason: "timeout"})
	assert.True(t, ok)
	require.Len(t, dispatcher.events, 1, "only the inbox; no late email or webhook")
	assert.Equal(t, notify.ChannelInApp, dispatcher.events[0].OnlyChannel)
}

func subscribe(t *testing.T, pool *pgxpool.Pool, env int32) {
	t.Helper()
	ctx := context.Background()
	_, err := pool.Exec(ctx, `INSERT INTO "user" (id, name, email, created_at, updated_at, locale)
		VALUES ('user-1', 'Sam', 'sam@example.test', NOW(), NOW(), 'de')`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO member (id, organization_id, user_id, created_at) VALUES ('m-1', 'org-1', 'user-1', NOW())`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO notification_preference (user_id, scope_type, scope_id, enabled)
		VALUES ('user-1', 'environment', $1, true)`, strconv.Itoa(int(env)))
	require.NoError(t, err)
}

func TestAlerterSkipsDeletedEnvironments(t *testing.T) {
	_, pool, _ := setup(t, 0)
	dispatcher := &recordingDispatcher{}
	ok := NewAlerter(queries.New(pool), dispatcher).Send(context.Background(), 999,
		uptime.Alert{Kind: uptime.AlertDown, IncidentID: 5, StartedAt: now, Reason: "timeout"})
	assert.True(t, ok, "nobody left to tell, so nothing is owed")
	assert.Empty(t, dispatcher.events)
}

// With the real dispatcher a subscribed member gets translated in-app
// notifications for both transitions.
func TestAlerterDeliversInApp(t *testing.T) {
	_, pool, ids := setup(t, 1)
	env := ids[0]
	ctx := context.Background()
	subscribe(t, pool, env)

	q := queries.New(pool)
	alerter := NewAlerter(q, notify.NewDispatcher(q, nil, notify.DestinationConfig{}))
	assert.True(t, alerter.Send(ctx, env, uptime.Alert{Kind: uptime.AlertDown, IncidentID: 5, StartedAt: now, Reason: "timeout"}))
	resolved := now.Add(11 * time.Minute)
	assert.True(t, alerter.Send(ctx, env, uptime.Alert{Kind: uptime.AlertRecovered, IncidentID: 5, StartedAt: now, ResolvedAt: &resolved}))
	var recoveredTitle, recoveredMessage string
	require.NoError(t, pool.QueryRow(ctx, `SELECT title, message FROM user_notification WHERE level = 'info'`).Scan(&recoveredTitle, &recoveredMessage))
	assert.Equal(t, "Umgebung: S · E ist wieder erreichbar", recoveredTitle)
	assert.Contains(t, recoveredMessage, "11 Minuten")

	// A retry (say for a failed webhook) reaches nobody twice, even after
	// they deleted the alert from their inbox.
	_, err := pool.Exec(ctx, `DELETE FROM user_notification WHERE level = 'info'`)
	require.NoError(t, err)
	assert.True(t, alerter.Send(ctx, env, uptime.Alert{Kind: uptime.AlertRecovered, IncidentID: 5, StartedAt: now, ResolvedAt: &resolved}))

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
	require.Len(t, got, 1, "the deleted recovery did not come back")
	assert.Equal(t, "error", got[0][0])
	assert.Equal(t, "Umgebung: S · E ist nicht erreichbar", got[0][1])
	assert.Contains(t, got[0][2], "(timeout)")
}
