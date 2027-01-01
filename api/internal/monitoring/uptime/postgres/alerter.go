package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/uptime"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
)

// Dispatcher is the notify surface the alerter needs. Recipients and
// destinations are sent separately so a retry can skip the recipients that
// already got the alert.
type Dispatcher interface {
	DispatchToRecipients(ctx context.Context, ev notify.Event, recipients []notify.Recipient) notify.DispatchResult
	DispatchToDestinations(ctx context.Context, ev notify.Event) notify.DispatchResult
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
		return a.dispatch(ctx, environmentID, alert, func(name string) notify.Event {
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
		return a.dispatch(ctx, environmentID, alert, func(name string) notify.Event {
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

// recipientSentKey marks that one recipient got one incident alert, so a
// retry for a failed webhook or mailbox does not put it in their inbox or
// mailbox again.
func recipientSentKey(alert uptime.Alert, userID string) string {
	return fmt.Sprintf("uptime.alert-sent.%d.%s.%s", alert.IncidentID, alert.Kind, userID)
}

func (a *Alerter) dispatch(ctx context.Context, environmentID int32, alert uptime.Alert, build func(name string) notify.Event) bool {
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

	// Destinations keep a completed marker per target, so on a retry only
	// the ones that failed are posted to.
	delivered := a.dispatcher.DispatchToDestinations(ctx, ev).Failed == 0

	subscribers, err := a.queries.GetEnvironmentNotificationSubscribers(ctx, queries.GetEnvironmentNotificationSubscribersParams{
		OrganizationID: env.OrganizationID,
		EnvironmentID:  strconv.Itoa(int(environmentID)),
	})
	if err != nil {
		slog.WarnContext(ctx, "uptime: failed to load alert subscribers", "environmentId", environmentID, "error", err)
		return false
	}
	// One dispatch per recipient with a dedup key of their own, marked
	// sent per recipient: a rejected address then costs a retry for that
	// address only.
	for _, u := range subscribers {
		key := recipientSentKey(alert, u.ID)
		sent, err := a.queries.IsLocked(ctx, key)
		if err != nil {
			slog.WarnContext(ctx, "uptime: failed to read alert marker", "environmentId", environmentID, "error", err)
			delivered = false
			continue
		}
		if sent {
			continue
		}
		perRecipient := ev
		perRecipient.DedupKey = ev.DedupKey + "." + u.ID
		res := a.dispatcher.DispatchToRecipients(ctx, perRecipient, []notify.Recipient{{ID: u.ID, Name: u.Name, Email: u.Email, Locale: u.Locale}})
		if res.Failed > 0 {
			delivered = false
			continue
		}
		if err := a.queries.AcquireLock(ctx, queries.AcquireLockParams{
			Key:     key,
			Expires: pgtype.Timestamp{Time: time.Now().UTC().Add(alertSentTTL), Valid: true},
		}); err != nil {
			slog.WarnContext(ctx, "uptime: failed to mark alert sent", "environmentId", environmentID, "error", err)
		}
	}
	return delivered
}
