package notify

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/mail"
	"github.com/friendsofshopware/shopmon/api/internal/metrics"
)

// Dispatcher resolves recipients' channel preferences, renders each event into
// their locale, and fans out delivery. It is the single entry point job code
// uses to notify users.
type Dispatcher struct {
	tr       *Translator
	prefs    PreferenceResolver
	locker   lockAcquirer
	channels map[ChannelName]Channel
	// destination is the organization-level channel; nil when not configured.
	destinations *destinationChannel
}

// NewDispatcher wires the default in-app and email channels, plus the
// organization and shop destinations when destinationCfg is usable. mailSvc may be nil
// (email delivery becomes a no-op).
func NewDispatcher(q *queries.Queries, mailSvc mail.Sender, destinationCfg DestinationConfig) *Dispatcher {
	tr := NewTranslator()
	d := &Dispatcher{
		tr:     tr,
		prefs:  queryResolver{q: q},
		locker: queryLocker{q: q},
		channels: map[ChannelName]Channel{
			ChannelInApp: &inAppChannel{q: q},
			ChannelEmail: &emailChannel{mail: mailSvc, tr: tr},
		},
	}
	if destinationCfg.AppSecret != "" && destinationCfg.Poster != nil {
		d.destinations = &destinationChannel{
			store:     q,
			poster:    destinationCfg.Poster,
			appSecret: destinationCfg.AppSecret,
			baseURL:   destinationCfg.FrontendURL,
			tr:        tr,
		}
	}
	return d
}

// Translator exposes the shared catalog so callers can render text outside the
// dispatch path if needed.
func (d *Dispatcher) Translator() *Translator { return d.tr }

// DispatchResult summarises what a Dispatch actually delivered. Callers that
// persist a "these recipients have been told" marker must consult it: without
// it a failed delivery is indistinguishable from a successful one, and marking
// regardless would suppress the alert forever.
type DispatchResult struct {
	// Delivered counts successful channel sends across all recipients.
	Delivered int
	// Failed counts channel sends that returned an error.
	Failed int
	// Skipped counts channels already delivered within the dedup window or
	// switched off by the recipient. A skip is not a
	// failure: nothing went wrong and there is nothing to retry.
	Skipped int
}

// Delivery reports whether the event reached at least one recipient and no
// channel failed. Only then is it safe to record the event as delivered.
func (r DispatchResult) Delivery() bool {
	return r.Delivered > 0 && r.Failed == 0
}

// Dispatch delivers an event to all recipients on their resolved channels. It
// never returns an error: per-recipient, per-channel failures are logged so one
// bad delivery cannot abort the rest (or the surrounding scrape). The returned
// DispatchResult reports what was delivered, for callers that record delivery
// state and must not mark a failed alert as sent.
func (d *Dispatcher) Dispatch(ctx context.Context, ev Event, recipients []Recipient) DispatchResult {
	var res DispatchResult
	meta := metaFor(ev.Type)

	d.dispatchRecipients(ctx, ev, meta, recipients, &res)
	// Destination delivery does not depend on anyone watching the environment. It runs last so
	// slow webhook posts never delay in-app and email delivery.
	d.dispatchDestinations(ctx, ev, meta, &res)
	return res
}

// DispatchToRecipients is Dispatch without the notification destinations,
// for callers that retry and track delivery per recipient themselves.
func (d *Dispatcher) DispatchToRecipients(ctx context.Context, ev Event, recipients []Recipient) DispatchResult {
	var res DispatchResult
	d.dispatchRecipients(ctx, ev, metaFor(ev.Type), recipients, &res)
	return res
}

// DispatchToDestinations is Dispatch for the notification destinations
// only. Each destination keeps its own completed marker, so a retry only
// posts to the ones that failed. Destinations are posted to in parallel, so
// under a deadline a broken endpoint cannot keep the others from their turn.
func (d *Dispatcher) DispatchToDestinations(ctx context.Context, ev Event) DispatchResult {
	var res DispatchResult
	if d.destinations == nil {
		return res
	}
	meta := metaFor(ev.Type)
	targets, err := d.destinations.targets(ctx, ev)
	if err != nil {
		slog.Warn("notify: failed to load notification destinations", "event", ev.Type, "organizationId", ev.OrgID, "error", err)
		metrics.RecordNotifyDelivery(ctx, metrics.OutcomeError, string(ChannelDestination))
		res.Failed++
	}

	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	for _, target := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var one DispatchResult
			if err := d.deliverDestination(ctx, target, ev, meta, &one); err != nil {
				slog.Warn("notify: destination delivery failed", "event", ev.Type, "organizationId", ev.OrgID, "error", err)
				metrics.RecordNotifyDelivery(ctx, metrics.OutcomeError, string(ChannelDestination))
				one.Failed++
			}
			mu.Lock()
			res.Delivered += one.Delivered
			res.Failed += one.Failed
			res.Skipped += one.Skipped
			mu.Unlock()
		}()
	}
	wg.Wait()
	return res
}

const (
	// emailClaimTTL is how long an in-flight email attempt blocks concurrent
	// senders. A crashed sender's claim expires after this, allowing a retry.
	emailClaimTTL = time.Minute
	// emailSendBudget bounds everything done while the claim is held: the
	// email sends and the completion write. Keeping it below emailClaimTTL
	// means the claim cannot expire mid-attempt, so no concurrent sender can
	// take it over and resend, and the release can only drop this attempt's
	// own claim.
	emailSendBudget = 45 * time.Second
)

// recipientDelivery is one recipient's resolved channels and rendered message.
type recipientDelivery struct {
	recipient Recipient
	channels  []ChannelName
	msg       RenderedMessage
}

// dispatchRecipients delivers the event to each recipient on their resolved
// channels. Preferences are resolved before the email claim is taken and
// in-app delivery runs after it is released, so neither can stretch the
// claimed window.
func (d *Dispatcher) dispatchRecipients(ctx context.Context, ev Event, meta eventMeta, recipients []Recipient, res *DispatchResult) {
	if len(recipients) == 0 {
		return
	}

	deliveries := make([]recipientDelivery, 0, len(recipients))
	wantsEmail := false
	for _, r := range recipients {
		channels := d.prefs.Channels(ctx, r, ev, meta.defaultChannels)
		if ev.OnlyChannel != "" {
			if slices.Contains(channels, ev.OnlyChannel) {
				channels = []ChannelName{ev.OnlyChannel}
			} else {
				channels = nil
			}
		}
		locale := r.Locale
		if locale == "" {
			locale = DefaultLocale
		}
		deliveries = append(deliveries, recipientDelivery{
			recipient: r,
			channels:  channels,
			msg: RenderedMessage{
				Title: d.tr.T(locale, ev.TitleKey, ev.Params),
				Body:  d.tr.T(locale, ev.MessageKey, ev.Params),
			},
		})
		wantsEmail = wantsEmail || slices.Contains(channels, ChannelEmail)
	}

	if wantsEmail {
		d.dispatchEmails(ctx, ev, meta, deliveries, res)
	}

	for _, dl := range deliveries {
		for _, name := range dl.channels {
			if name == ChannelEmail {
				continue
			}
			d.send(ctx, name, dl, ev, res)
		}
	}
}

// dispatchEmails sends the email channel for every recipient that wants it.
// Email dedup is decided once per event, not per recipient. A short claim
// marks an attempt in flight; only a fully successful attempt writes the
// completed marker that suppresses email for the event's dedup window. An
// attempt that is in flight elsewhere, or whose state cannot be read, counts
// as failed so callers that record delivery retry instead of marking it.
func (d *Dispatcher) dispatchEmails(ctx context.Context, ev Event, meta eventMeta, deliveries []recipientDelivery, res *DispatchResult) {
	notSent := func(failed bool) {
		for _, dl := range deliveries {
			if !slices.Contains(dl.channels, ChannelEmail) {
				continue
			}
			if failed {
				metrics.RecordNotifyDelivery(ctx, metrics.OutcomeError, string(ChannelEmail))
				res.Failed++
			} else {
				res.Skipped++
			}
		}
	}

	claimed := meta.emailDedupTTL > 0
	emailLockKey := "alert_" + cmp.Or(ev.DeliveryDedupKey, ev.DedupKey)
	emailCompletedKey := emailLockKey + "_completed"
	if claimed {
		completed, err := d.locker.isHeld(ctx, emailCompletedKey)
		if err != nil {
			slog.ErrorContext(ctx, "notify: failed to read email completion marker", "key", emailCompletedKey, "error", err)
			notSent(true)
			return
		}
		if completed {
			notSent(false)
			return
		}
		acquired, err := d.locker.acquire(ctx, emailLockKey, emailClaimTTL)
		if err != nil || !acquired {
			notSent(true)
			return
		}
		defer d.locker.release(ctx, emailLockKey)

		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, emailSendBudget)
		defer cancel()

		// Another sender may have completed between the read and acquire.
		completed, err = d.locker.isHeld(ctx, emailCompletedKey)
		if err != nil {
			slog.ErrorContext(ctx, "notify: failed to recheck email completion marker", "key", emailCompletedKey, "error", err)
			notSent(true)
			return
		}
		if completed {
			notSent(false)
			return
		}
	}

	sent, failed := false, false
	for _, dl := range deliveries {
		if !slices.Contains(dl.channels, ChannelEmail) {
			continue
		}
		switch d.send(ctx, ChannelEmail, dl, ev, res) {
		case sendDelivered:
			sent = true
		case sendFailed:
			failed = true
		}
	}
	if claimed && sent && !failed {
		if _, err := d.locker.acquire(ctx, emailCompletedKey, meta.emailDedupTTL); err != nil {
			slog.ErrorContext(ctx, "notify: failed to record email completion", "key", emailCompletedKey, "error", err)
			res.Failed++
		}
	}
}

type sendOutcome int

const (
	sendSkipped sendOutcome = iota
	sendDelivered
	sendFailed
)

// send delivers one channel to one recipient and records the outcome in res.
func (d *Dispatcher) send(ctx context.Context, name ChannelName, dl recipientDelivery, ev Event, res *DispatchResult) sendOutcome {
	ch, ok := d.channels[name]
	if !ok {
		res.Skipped++
		return sendSkipped
	}
	if err := ch.Send(ctx, dl.recipient, ev, dl.msg); err != nil {
		slog.Warn("notify: channel delivery failed",
			"channel", name, "event", ev.Type, "userId", dl.recipient.ID, "error", err)
		metrics.RecordNotifyDelivery(ctx, metrics.OutcomeError, string(name))
		res.Failed++
		return sendFailed
	}
	metrics.RecordNotifyDelivery(ctx, metrics.OutcomeOK, string(name))
	res.Delivered++
	return sendDelivered
}

// dispatchDestinations posts the event once to each configured destination (the
// organization's and the shop's), deduped per webhook with the same window as
// email so a flapping check does not flood the channel.
func (d *Dispatcher) dispatchDestinations(ctx context.Context, ev Event, meta eventMeta, res *DispatchResult) {
	if d.destinations == nil {
		return
	}

	targets, err := d.destinations.targets(ctx, ev)
	if err != nil {
		slog.Warn("notify: failed to load notification destinations", "event", ev.Type, "organizationId", ev.OrgID, "error", err)
		metrics.RecordNotifyDelivery(ctx, metrics.OutcomeError, string(ChannelDestination))
		res.Failed++
	}

	for _, target := range targets {
		if err := d.deliverDestination(ctx, target, ev, meta, res); err != nil {
			slog.Warn("notify: destination delivery failed", "event", ev.Type, "organizationId", ev.OrgID, "error", err)
			metrics.RecordNotifyDelivery(ctx, metrics.OutcomeError, string(ChannelDestination))
			res.Failed++
		}
	}
}

// A completed marker is written only after a successful send. A held attempt
// without that marker is retryable, including when failed-send cleanup failed.
func (d *Dispatcher) deliverDestination(ctx context.Context, target destinationTarget, ev Event, meta eventMeta, res *DispatchResult) error {
	key := cmp.Or(ev.DestinationDedupKey, ev.DeliveryDedupKey, ev.DedupKey)
	lockKey := target.lockKey(key)
	completedKey := lockKey + "_completed"
	if meta.emailDedupTTL > 0 {
		completed, err := d.locker.isHeld(ctx, completedKey)
		if err != nil {
			return err
		}
		if completed {
			res.Skipped++
			return nil
		}
		acquired, err := d.locker.acquire(ctx, lockKey, time.Minute)
		if err != nil {
			return err
		}
		if !acquired {
			return fmt.Errorf("destination delivery in progress")
		}
		defer d.locker.release(ctx, lockKey)
		// A concurrent sender may have completed between the first read and acquire.
		completed, err = d.locker.isHeld(ctx, completedKey)
		if err != nil {
			return err
		}
		if completed {
			res.Skipped++
			return nil
		}
	}
	sendCtx, cancel := context.WithTimeout(ctx, destinationTimeout)
	defer cancel()
	if err := d.destinations.Send(sendCtx, target.dsn, ev); err != nil {
		return err
	}
	if meta.emailDedupTTL > 0 {
		if _, err := d.locker.acquire(ctx, completedKey, meta.emailDedupTTL); err != nil {
			return err
		}
	}
	metrics.RecordNotifyDelivery(ctx, metrics.OutcomeOK, string(ChannelDestination))
	res.Delivered++
	return nil
}
