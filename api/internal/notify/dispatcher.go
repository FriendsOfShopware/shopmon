package notify

import (
	"context"
	"fmt"
	"log/slog"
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

const (
	// emailClaimTTL is how long an in-flight email attempt blocks concurrent
	// senders. A crashed sender's claim expires after this, allowing a retry.
	emailClaimTTL = time.Minute
	// emailSendBudget caps all email sends of one attempt, leaving headroom to
	// write the completed marker before the claim expires.
	emailSendBudget = 45 * time.Second
)

// dispatchRecipients delivers the event to each recipient on their resolved
// channels.
func (d *Dispatcher) dispatchRecipients(ctx context.Context, ev Event, meta eventMeta, recipients []Recipient, res *DispatchResult) {
	if len(recipients) == 0 {
		return
	}

	// Email dedup is decided once per event, not per recipient. A short claim
	// marks an attempt in flight; only a fully successful attempt writes the
	// completed marker that suppresses email for the event's dedup window. An
	// attempt that is in flight elsewhere, or whose state cannot be read, counts
	// as failed so callers that record delivery retry instead of marking it.
	emailAllowed := true
	emailLockKey := "alert_" + ev.DedupKey
	emailCompletedKey := emailLockKey + "_completed"
	emailLockHeld := false
	emailPending := false
	// emailCtx bounds the email sends, and only those, to the claim's lifetime:
	// a send outliving the claim could be duplicated by a concurrent sender.
	// In-app delivery keeps the caller's context so a stalled SMTP server
	// cannot cancel it.
	emailCtx := ctx
	if meta.emailDedupTTL > 0 {
		completed, err := d.locker.isHeld(ctx, emailCompletedKey)
		emailAllowed = false
		if err != nil {
			slog.ErrorContext(ctx, "notify: failed to read email completion marker", "key", emailCompletedKey, "error", err)
			emailPending = true
		} else if !completed {
			acquired, err := d.locker.acquire(ctx, emailLockKey, emailClaimTTL)
			emailLockHeld = acquired
			emailPending = err != nil || !acquired
			if acquired {
				defer d.locker.release(ctx, emailLockKey)
				var cancel context.CancelFunc
				emailCtx, cancel = context.WithTimeout(ctx, emailSendBudget)
				defer cancel()
				// Another sender may have completed between the read and acquire.
				completed, err = d.locker.isHeld(ctx, emailCompletedKey)
				if err != nil {
					slog.ErrorContext(ctx, "notify: failed to recheck email completion marker", "key", emailCompletedKey, "error", err)
				}
				emailAllowed = err == nil && !completed
				emailPending = err != nil
			}
		}
	}

	emailSent := false
	emailFailed := false

	for _, r := range recipients {
		channels := d.prefs.Channels(ctx, r, ev, meta.defaultChannels)

		locale := r.Locale
		if locale == "" {
			locale = DefaultLocale
		}
		msg := RenderedMessage{
			Title: d.tr.T(locale, ev.TitleKey, ev.Params),
			Body:  d.tr.T(locale, ev.MessageKey, ev.Params),
		}

		for _, name := range channels {
			if name == ChannelEmail && !emailAllowed {
				if emailPending {
					metrics.RecordNotifyDelivery(ctx, metrics.OutcomeError, string(name))
					res.Failed++
				} else {
					res.Skipped++
				}
				continue
			}
			ch, ok := d.channels[name]
			if !ok {
				res.Skipped++
				continue
			}
			sendCtx := ctx
			if name == ChannelEmail {
				sendCtx = emailCtx
			}
			if err := ch.Send(sendCtx, r, ev, msg); err != nil {
				slog.Warn("notify: channel delivery failed",
					"channel", name, "event", ev.Type, "userId", r.ID, "error", err)
				metrics.RecordNotifyDelivery(ctx, metrics.OutcomeError, string(name))
				res.Failed++
				if name == ChannelEmail {
					emailFailed = true
				}
				continue
			}
			metrics.RecordNotifyDelivery(ctx, metrics.OutcomeOK, string(name))
			res.Delivered++
			if name == ChannelEmail {
				emailSent = true
			}
		}
	}
	if emailLockHeld && emailSent && !emailFailed {
		if _, err := d.locker.acquire(ctx, emailCompletedKey, meta.emailDedupTTL); err != nil {
			slog.ErrorContext(ctx, "notify: failed to record email completion", "key", emailCompletedKey, "error", err)
			res.Failed++
		}
	}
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
	key := ev.DestinationDedupKey
	if key == "" {
		key = ev.DedupKey
	}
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
