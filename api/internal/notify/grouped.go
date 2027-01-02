package notify

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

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
	// Build creates the message for some of the environments, or reports false
	// when the target was told everything already. A target is a person's
	// channel or a shared destination. The DedupKey must name what the message
	// is about, so that overlapping runs recognize it.
	Build func(target string, environmentIDs []int32) (Event, bool)
	// Delivered is called for every target that got its message. If others
	// failed, the caller has to remember it and leave it out on the retry.
	Delivered func(target string, environmentIDs []int32)
}

// DispatchGrouped delivers a grouped event.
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
			channels, err := d.prefs.Channels(ctx, r, scoped(environmentID), meta.defaultChannels)
			if err != nil {
				// Unlike Dispatch, the caller retries: wait for the real settings.
				res.Failed++
				continue
			}
			for _, channel := range channels {
				key := inbox{r.ID, channel}
				if _, ok := watched[key]; !ok {
					inboxes = append(inboxes, key)
				}
				watched[key] = append(watched[key], environmentID)
			}
		}
	}
	deliver := func(target string, environmentIDs []int32, send func(Event, *DispatchResult)) {
		ev, ok := group.Build(target, environmentIDs)
		if !ok {
			res.Skipped++
			return
		}
		var one DispatchResult
		send(ev, &one)
		res.Delivered += one.Delivered
		res.Skipped += one.Skipped
		res.Failed += one.Failed
		if one.Failed == 0 {
			group.Delivered(target, environmentIDs)
		}
	}
	for _, key := range inboxes {
		deliver("user:"+key.userID+":"+string(key.channel), watched[key], func(ev Event, one *DispatchResult) {
			d.deliverGrouped(ctx, recipients[key.userID], key.channel, ev, meta, one)
		})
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
		// The identity holds the credentials, so only its hash leaves here.
		deliver(fmt.Sprintf("destination:%x", sha256.Sum256([]byte(id))), covered[id], func(ev Event, one *DispatchResult) {
			if err := d.deliverDestination(ctx, targets[id], ev, meta, one); err != nil {
				slog.Warn("notify: destination delivery failed", "event", group.Type, "organizationId", group.OrgID, "error", err)
				metrics.RecordNotifyDelivery(ctx, metrics.OutcomeError, string(ChannelDestination))
				one.Failed++
			}
		})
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

	// Overlapping runs must not turn a message that was read or deleted unread
	// again. As for webhooks, an attempt that is in flight counts as failed.
	key := "alert_" + ev.DedupKey + ":" + r.ID + "_" + string(channel)
	if err := d.once(ctx, key, meta.emailDedupTTL, func() error {
		if d.send(ctx, channel, dl, ev, res) == sendFailed {
			return errSendFailed
		}
		return nil
	}); errors.Is(err, errAlreadyDone) {
		res.Skipped++
	} else if err != nil && !errors.Is(err, errSendFailed) {
		slog.ErrorContext(ctx, "notify: failed to track delivery", "event", ev.Type, "channel", channel, "userId", r.ID, "error", err)
		res.Failed++
	}
}

var (
	errAlreadyDone = errors.New("already delivered")
	// errSendFailed is logged and counted by send.
	errSendFailed = errors.New("send failed")
)

// once runs send unless it already succeeded for the key within ttl.
func (d *Dispatcher) once(ctx context.Context, key string, ttl time.Duration, send func() error) error {
	acquired, err := d.locker.acquire(ctx, key, time.Minute)
	if err != nil {
		return err
	}
	if !acquired {
		return errors.New("delivery in progress")
	}
	defer d.locker.release(ctx, key)
	completedKey := key + "_completed"
	completed, err := d.locker.isHeld(ctx, completedKey)
	if err != nil {
		return err
	}
	if completed {
		return errAlreadyDone
	}
	if err := send(); err != nil {
		return err
	}
	_, err = d.locker.acquire(ctx, completedKey, ttl)
	return err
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
