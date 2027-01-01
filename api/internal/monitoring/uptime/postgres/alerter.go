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

// recipientSentKey marks that one recipient got one incident alert on one
// channel, so a retry for a failed webhook or mailbox does not put it in
// their inbox or mailbox again.
func recipientSentKey(alert uptime.Alert, userID string, channel notify.ChannelName) string {
	return fmt.Sprintf("uptime.alert-sent.%d.%s.%s.%s", alert.IncidentID, alert.Kind, userID, channel)
}

// emailBudget and destinationBudget bound the two kinds of network delivery
// in one Send, so a stalled mail relay or webhook cannot hold an uptime check
// slot for long. Each has its own budget so one slow kind never starves the
// other, and inbox delivery runs first, outside both. Whatever is not sent in
// time stays unmarked and is retried on the next check.
const (
	localBudget          = 10 * time.Second
	incidentLookupBudget = 5 * time.Second
	emailBudget          = 20 * time.Second
	destinationBudget    = 20 * time.Second
)

func (a *Alerter) dispatch(ctx context.Context, environmentID int32, alert uptime.Alert, build func(name string) notify.Event) bool {
	// The lookups and the inbox pass are local, but a blocked row lock must
	// still not hold the check slot: they get their own short budget.
	localCtx, cancelLocal := context.WithTimeout(ctx, localBudget)
	defer cancelLocal()

	env, err := a.queries.GetEnvironmentByID(localCtx, environmentID)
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

	delivered := true
	subscribers, err := a.queries.GetEnvironmentNotificationSubscribers(localCtx, queries.GetEnvironmentNotificationSubscribersParams{
		OrganizationID: env.OrganizationID,
		EnvironmentID:  strconv.Itoa(int(environmentID)),
	})
	if err != nil {
		slog.WarnContext(ctx, "uptime: failed to load alert subscribers", "environmentId", environmentID, "error", err)
		delivered = false
	}
	recipients := make([]notify.Recipient, 0, len(subscribers))
	for _, u := range subscribers {
		recipients = append(recipients, notify.Recipient{ID: u.ID, Name: u.Name, Email: u.Email, Locale: u.Locale})
	}

	// Inbox first, for everyone: it is a local write and must never wait
	// behind a slow mail relay or webhook.
	if !a.sendToRecipients(localCtx, environmentID, alert, ev, recipients, notify.ChannelInApp) {
		delivered = false
	}

	// A down alert that waited behind a slow relay must not reach anyone
	// after the shop is back: check again before each network pass.
	if owed, err := a.stillOwed(ctx, alert); err != nil {
		return false
	} else if !owed {
		return true
	}
	emailCtx, cancelEmail := context.WithTimeout(ctx, emailBudget)
	if !a.sendToRecipients(emailCtx, environmentID, alert, ev, recipients, notify.ChannelEmail) {
		delivered = false
	}
	cancelEmail()

	if owed, err := a.stillOwed(ctx, alert); err != nil {
		return false
	} else if !owed {
		return true
	}
	// Destinations keep a completed marker per target, so on a retry only
	// the ones that failed are posted to.
	destCtx, cancelDest := context.WithTimeout(ctx, destinationBudget)
	if a.dispatcher.DispatchToDestinations(destCtx, ev).Failed > 0 {
		delivered = false
	}
	cancelDest()

	return delivered
}

// stillOwed reports whether a down alert's incident is still open. Recovery
// alerts are always still owed. The read has its own short deadline; when it
// fails the caller stops and leaves the alert to the next check, because a
// timeout says nothing about whether the incident closed.
func (a *Alerter) stillOwed(ctx context.Context, alert uptime.Alert) (bool, error) {
	if alert.Kind != uptime.AlertDown {
		return true, nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, incidentLookupBudget)
	defer cancel()
	open, err := a.queries.IsUptimeIncidentOpen(lookupCtx, alert.IncidentID)
	if err != nil {
		slog.WarnContext(ctx, "uptime: failed to check incident before alerting", "incidentId", alert.IncidentID, "error", err)
		return false, err
	}
	return open, nil
}

// sendToRecipients delivers one channel to each recipient separately, each
// with its own dedup key and sent marker: a rejected address then costs a
// retry of that email only, and never reopens the inbox alert.
func (a *Alerter) sendToRecipients(ctx context.Context, environmentID int32, alert uptime.Alert, ev notify.Event, recipients []notify.Recipient, channel notify.ChannelName) bool {
	delivered := true
	for _, r := range recipients {
		if ctx.Err() != nil {
			return false // out of budget: the rest waits for the next check
		}
		key := recipientSentKey(alert, r.ID, channel)
		sent, err := a.queries.IsLocked(ctx, key)
		if err != nil {
			slog.WarnContext(ctx, "uptime: failed to read alert marker", "environmentId", environmentID, "error", err)
			delivered = false
			continue
		}
		if sent {
			continue
		}
		one := ev
		one.DedupKey = ev.DedupKey + "." + r.ID
		one.OnlyChannel = channel
		if res := a.dispatcher.DispatchToRecipients(ctx, one, []notify.Recipient{r}); res.Failed > 0 {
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
