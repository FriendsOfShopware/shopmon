package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/uptime"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
)

// Dispatcher is the notify surface the alerter needs.
type Dispatcher interface {
	Dispatch(ctx context.Context, ev notify.Event, recipients []notify.Recipient) notify.DispatchResult
}

// Alerter sends uptime transitions through the notify package to the
// environment's subscribers and notification destinations.
type Alerter struct {
	queries    *queries.Queries
	dispatcher Dispatcher
}

var _ uptime.Alerter = (*Alerter)(nil)

func NewAlerter(q *queries.Queries, dispatcher Dispatcher) *Alerter {
	return &Alerter{queries: q, dispatcher: dispatcher}
}

// Send dispatches one incident alert. The dedup key names the incident, so
// a retry only reaches the channels that did not get it yet.
func (a *Alerter) Send(ctx context.Context, environmentID int32, alert uptime.Alert) bool {
	switch alert.Kind {
	case uptime.AlertDown:
		return a.dispatch(ctx, environmentID, func(name string) notify.Event {
			return notify.Event{
				Type:       notify.EventUptimeDown,
				Level:      notify.LevelError,
				DedupKey:   fmt.Sprintf("environment.uptime-down.%d.%d", environmentID, alert.IncidentID),
				TitleKey:   "notification.uptimeDown.title",
				MessageKey: "notification.uptimeDown.message",
				Params:     map[string]any{"name": name, "reason": alert.Reason},
			}
		})
	case uptime.AlertRecovered:
		minutes := 1
		if alert.ResolvedAt != nil {
			minutes = max(1, int(math.Ceil(alert.ResolvedAt.Sub(alert.StartedAt).Minutes())))
		}
		return a.dispatch(ctx, environmentID, func(name string) notify.Event {
			return notify.Event{
				Type:       notify.EventUptimeRecovered,
				Level:      notify.LevelInfo,
				DedupKey:   fmt.Sprintf("environment.uptime-recovered.%d.%d", environmentID, alert.IncidentID),
				TitleKey:   "notification.uptimeRecovered.title",
				MessageKey: "notification.uptimeRecovered.message",
				Params:     map[string]any{"name": name, "minutes": minutes},
			}
		})
	}
	return true
}

func (a *Alerter) dispatch(ctx context.Context, environmentID int32, build func(name string) notify.Event) bool {
	env, err := a.queries.GetEnvironmentByID(ctx, environmentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return true // deleted meanwhile: nobody to tell
	}
	if err != nil {
		slog.ErrorContext(ctx, "uptime: failed to load environment for alert", "environmentId", environmentID, "error", err)
		return false
	}
	name := env.Name
	if env.ShopName != nil && *env.ShopName != "" {
		name = *env.ShopName + " · " + env.Name
	}

	ev := build(name)
	ev.ScopeType = notify.ScopeEnvironment
	ev.ScopeID = strconv.Itoa(int(environmentID))
	ev.OrgID = env.OrganizationID
	ev.Link = notify.Link{
		Name:   "account.environments.detail",
		Params: map[string]string{"environmentId": strconv.Itoa(int(environmentID))},
	}

	subscribers, err := a.queries.GetEnvironmentNotificationSubscribers(ctx, queries.GetEnvironmentNotificationSubscribersParams{
		OrganizationID: env.OrganizationID,
		EnvironmentID:  strconv.Itoa(int(environmentID)),
	})
	if err != nil {
		// Destinations do not depend on subscribers, so still dispatch, but
		// count it as failed so the subscribers get it on a retry.
		slog.WarnContext(ctx, "uptime: failed to load alert subscribers", "environmentId", environmentID, "error", err)
	}
	recipients := make([]notify.Recipient, 0, len(subscribers))
	for _, u := range subscribers {
		recipients = append(recipients, notify.Recipient{ID: u.ID, Name: u.Name, Email: u.Email, Locale: u.Locale})
	}
	res := a.dispatcher.Dispatch(ctx, ev, recipients)
	return err == nil && res.Failed == 0
}
