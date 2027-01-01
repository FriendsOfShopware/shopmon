package notify

import (
	"context"
	"log/slog"
	"strconv"

	"github.com/friendsofshopware/shopmon/api/internal/delivery"
	"github.com/friendsofshopware/shopmon/api/internal/metrics"
)

// GroupedEvent is one event that concerns several environments of an
// organization. Everybody gets a single message about the environments they
// watch and have the event switched on for.
type GroupedEvent struct {
	Type           EventType
	OrgID          string
	EnvironmentIDs []int32
	// Recipients are the people watching each environment.
	Recipients map[int32][]Recipient
	// Build creates the message for some of the environments. Its DedupKey
	// must name what the message is about, so that a retry is recognized.
	Build func(environmentIDs []int32) Event
}

// DispatchGrouped delivers a grouped event. A retry with the same content
// skips everybody who already got it.
func (d *Dispatcher) DispatchGrouped(ctx context.Context, group GroupedEvent) DispatchResult {
	var res DispatchResult
	meta := metaFor(group.Type)
	scoped := func(environmentID int32) Event {
		return Event{
			Type: group.Type, OrgID: group.OrgID,
			ScopeType: ScopeEnvironment, ScopeID: strconv.Itoa(int(environmentID)),
		}
	}

	type inbox struct {
		userID  string
		channel ChannelName
	}
	var inboxes []inbox
	recipients := make(map[string]Recipient)
	watched := make(map[inbox][]int32)
	for _, environmentID := range group.EnvironmentIDs {
		for _, r := range group.Recipients[environmentID] {
			recipients[r.ID] = r
			for _, channel := range d.prefs.Channels(ctx, r, scoped(environmentID), meta.defaultChannels) {
				key := inbox{r.ID, channel}
				if _, ok := watched[key]; !ok {
					inboxes = append(inboxes, key)
				}
				watched[key] = append(watched[key], environmentID)
			}
		}
	}
	for _, key := range inboxes {
		d.deliverGrouped(ctx, recipients[key.userID], key.channel, group.Build(watched[key]), meta, &res)
	}

	if d.destinations == nil {
		return res
	}
	var order []string
	targets := make(map[string]destinationTarget)
	covered := make(map[string][]int32)
	for _, environmentID := range group.EnvironmentIDs {
		found, err := d.destinations.targets(ctx, scoped(environmentID))
		if err != nil {
			slog.Warn("notify: failed to load notification destinations", "event", group.Type, "organizationId", group.OrgID, "error", err)
			metrics.RecordNotifyDelivery(ctx, metrics.OutcomeError, string(ChannelDestination))
			res.Failed++
		}
		for _, target := range found {
			id := delivery.Identity(target.dsn)
			if _, ok := targets[id]; !ok {
				targets[id] = target
				order = append(order, id)
			}
			covered[id] = append(covered[id], environmentID)
		}
	}
	for _, id := range order {
		if err := d.deliverDestination(ctx, targets[id], group.Build(covered[id]), meta, &res); err != nil {
			slog.Warn("notify: destination delivery failed", "event", group.Type, "organizationId", group.OrgID, "error", err)
			metrics.RecordNotifyDelivery(ctx, metrics.OutcomeError, string(ChannelDestination))
			res.Failed++
		}
	}
	return res
}

func (d *Dispatcher) deliverGrouped(ctx context.Context, r Recipient, channel ChannelName, ev Event, meta eventMeta, res *DispatchResult) {
	dl := d.render(r, []ChannelName{channel}, ev)
	if channel == ChannelEmail {
		// The email marker is per event, but everybody gets their own message.
		ev.DedupKey += ":" + r.ID
		d.dispatchEmails(ctx, ev, meta, []recipientDelivery{dl}, res)
		return
	}

	// A retry must not turn a message that was read or deleted unread again.
	completedKey := "alert_" + ev.DedupKey + ":" + r.ID + "_" + string(channel) + "_completed"
	completed, err := d.locker.isHeld(ctx, completedKey)
	if err != nil {
		res.Failed++
		return
	}
	if completed {
		res.Skipped++
		return
	}
	if d.send(ctx, channel, dl, ev, res) == sendDelivered {
		if _, err := d.locker.acquire(ctx, completedKey, meta.emailDedupTTL); err != nil {
			res.Failed++
		}
	}
}

// render prepares an event for one recipient in their language.
func (d *Dispatcher) render(r Recipient, channels []ChannelName, ev Event) recipientDelivery {
	locale := r.Locale
	if locale == "" {
		locale = DefaultLocale
	}
	return recipientDelivery{
		recipient: r,
		channels:  channels,
		msg: RenderedMessage{
			Title: d.tr.T(locale, ev.TitleKey, ev.Params),
			Body:  d.tr.T(locale, ev.MessageKey, ev.Params),
		},
	}
}
