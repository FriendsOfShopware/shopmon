package scrape

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/checker"
)

// environmentLink builds the frontend route reference for an environment detail
// page, shared by all environment notifications.
func environmentLink(envID int32) notify.Link {
	return notify.Link{
		Name: "account.environments.detail",
		Params: map[string]string{
			"environmentId": strconv.Itoa(int(envID)),
		},
	}
}

// environmentRecipients resolves the subscribers of an environment into notify
// recipients.
//
// The error is returned rather than folded into an empty list: a caller that
// records "these recipients were told" must be able to tell a lookup failure
// from a genuinely unsubscribed environment. Marking on failure would drop the
// alert permanently. Callers that only dispatch may ignore it.
func (h *Service) environmentRecipients(ctx context.Context, env queries.GetAllEnvironmentsRow) ([]notify.Recipient, error) {
	subscribers, err := h.queries.GetEnvironmentNotificationSubscribers(ctx, queries.GetEnvironmentNotificationSubscribersParams{
		OrganizationID: env.OrganizationID,
		EnvironmentID:  strconv.Itoa(int(env.ID)),
	})
	if err != nil {
		slog.Warn("failed to get notification subscribers", "environmentId", env.ID, "error", err)
		return nil, fmt.Errorf("get notification subscribers: %w", err)
	}

	recipients := make([]notify.Recipient, 0, len(subscribers))
	for _, u := range subscribers {
		recipients = append(recipients, notify.Recipient{
			ID:     u.ID,
			Name:   u.Name,
			Email:  u.Email,
			Locale: u.Locale,
		})
	}
	return recipients, nil
}

func (h *Service) notifyCertificateExpiry(ctx context.Context, env queries.GetAllEnvironmentsRow, checks []checker.Check, ignores []string) {
	const checkID = "https.certificate_expiry"
	if slices.Contains(ignores, checkID) {
		return
	}
	for _, check := range checks {
		if check.ID != checkID || check.Level != checker.StatusYellow {
			continue
		}
		key := fmt.Sprintf("environment.certificate-expiring.%d.%s", env.ID, check.MessageParams["expiresAt"])
		completedKey := key + ".delivered"
		held, err := h.queries.IsLocked(ctx, completedKey)
		if err != nil {
			slog.ErrorContext(ctx, "failed to read certificate alert delivery state", "environmentId", env.ID, "error", err)
			return
		}
		if held {
			return
		}
		recipients, err := h.environmentRecipients(ctx, env)
		if err != nil {
			return
		}
		result := h.notifier.Dispatch(ctx, notify.Event{
			Type:       notify.EventCertificateExpiring,
			Level:      notify.LevelWarning,
			ScopeType:  notify.ScopeEnvironment,
			ScopeID:    strconv.Itoa(int(env.ID)),
			OrgID:      env.OrganizationID,
			DedupKey:   key,
			TitleKey:   "notification.certificateExpiring.title",
			MessageKey: "notification.certificateExpiring.message",
			Params: map[string]any{
				"name":      environmentDisplayName(env.Name, env.ShopName),
				"expiresAt": check.MessageParams["expiresAt"],
			},
			Link: environmentLink(env.ID),
		}, recipients)
		if result.Delivery() {
			if err := h.queries.AcquireLock(ctx, queries.AcquireLockParams{
				Key:     completedKey,
				Expires: pgtype.Timestamp{Time: time.Now().UTC().Add(24 * time.Hour), Valid: true},
			}); err != nil {
				slog.ErrorContext(ctx, "failed to record certificate alert delivery", "environmentId", env.ID, "error", err)
			}
		}
		return
	}
}

func environmentDisplayName(name string, shopName *string) string {
	if shopName != nil && *shopName != "" {
		return *shopName + " · " + name
	}
	return name
}

// statusTransition captures a recorded status change so the caller can persist
// it to the timeline within the scrape transaction.
type statusTransition struct {
	oldStatus string
	newStatus string
	reasons   []notify.StatusReason
	degraded  bool
	// silent transitions go on the timeline without a notification.
	silent bool
	// newProblems is set when the status stayed red and more checks turned red.
	newProblems *newProblems
	// redChecks are the IDs of the checks that turned red with a status change.
	redChecks []string
}

// statusTransitionFor describes a status change (in either direction)
// together with the checks that explain it. Nil when the weight is unchanged.
func statusTransitionFor(oldStatus string, oldChecks []queries.EnvironmentCheck, newChecks []checker.Check, newStatus string) *statusTransition {
	oldWeight := statusWeight[oldStatus]
	newWeight := statusWeight[newStatus]
	if newWeight == oldWeight {
		return nil // unchanged
	}
	degraded := newWeight > oldWeight
	return &statusTransition{
		oldStatus: oldStatus,
		newStatus: newStatus,
		reasons:   computeStatusReasons(oldChecks, newChecks, degraded),
		degraded:  degraded,
	}
}

// silenceRoutineAdvisories keeps a status change off the notifications when it
// only comes from advisories that are not urgent and the weekly summary has
// them. It runs after the matches of this scrape are stored, because the
// summary is made from those. The checks know more: they also judge Shopware
// packages that the package list does not name, or a shop without a list.
func silenceRoutineAdvisories(ctx context.Context, q *queries.Queries, environmentID int32, res *scrapeResult) error {
	t := res.transition
	if t == nil || t.silent {
		return nil
	}
	change := routineAdvisoryChange(res.decision.oldChecks, res.checks, res.decision.ignores, t.degraded)
	if !change.only {
		return nil
	}
	if change.fixed {
		// Without a package list the status message announced them.
		state, err := q.GetEnvironmentSbomState(ctx, environmentID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read sbom state: %w", err)
		}
		t.silent = state.ComponentCount > 0
		return nil
	}
	if len(change.appeared) > 0 {
		rows, err := q.ListEnvironmentMatchedAdvisories(ctx, environmentID)
		if err != nil {
			return fmt.Errorf("list matched advisories: %w", err)
		}
		matched := make(map[string]bool, len(rows))
		for _, row := range rows {
			matched[checker.SecurityCheckID(stringValue(row.Cve), stringValue(row.GhsaID), row.AdvisoryID)] = true
		}
		for _, id := range change.appeared {
			if !matched[id] {
				return nil
			}
		}
	}
	t.silent = true
	return nil
}

func stringValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// advisoryChange describes the part that advisories have in a status change.
type advisoryChange struct {
	// only is true when nothing but advisories that are not urgent explains it.
	only bool
	// appeared lists the checks of new ones.
	appeared []string
	// fixed is true when one is gone, rather than only rated lower.
	fixed bool
}

func routineAdvisoryChange(oldChecks []queries.EnvironmentCheck, newChecks []checker.Check, ignores []string, degraded bool) advisoryChange {
	oldLevel := make(map[string]string, len(oldChecks))
	newLevel := make(map[string]string, len(newChecks))
	ids := make(map[string]bool, len(oldChecks)+len(newChecks))
	for _, c := range oldChecks {
		oldLevel[c.CheckID] = c.Level
		ids[c.CheckID] = true
	}
	for _, c := range newChecks {
		newLevel[c.ID] = string(c.Level)
		ids[c.ID] = true
	}

	var change advisoryChange
	for id := range ids {
		before, after := checkWeight(oldLevel[id]), checkWeight(newLevel[id])
		if slices.Contains(ignores, id) || before == after || (after > before) != degraded {
			continue
		}
		routine := newLevel[id] == "yellow" || (!degraded && oldLevel[id] == "yellow")
		if !checker.IsAdvisoryCheck(id) || !routine {
			return advisoryChange{}
		}
		change.only = true
		switch {
		case degraded:
			change.appeared = append(change.appeared, id)
		case newLevel[id] != "yellow":
			change.fixed = true
		}
	}
	return change
}

// dispatchStatusTransition sends the degraded, recovered or new problems
// notification for a committed transition.
func (h *Service) dispatchStatusTransition(ctx context.Context, env queries.GetAllEnvironmentsRow, t *statusTransition) {
	shopName := env.ShopName
	envDetail, err := h.queries.GetEnvironmentByID(ctx, env.ID)
	switch {
	case err != nil:
		slog.WarnContext(ctx, "failed to reload environment for status notification, using the scraped shop name", "environmentId", env.ID, "error", err)
	case envDetail.ShopName != nil && *envDetail.ShopName != "":
		shopName = envDetail.ShopName
	}

	ev := notify.Event{
		Level:     notify.LevelInfo,
		ScopeType: notify.ScopeEnvironment,
		ScopeID:   strconv.Itoa(int(env.ID)),
		OrgID:     env.OrganizationID,
		Params: map[string]any{
			"name": environmentDisplayName(env.Name, shopName),
			"from": t.oldStatus,
			"to":   t.newStatus,
		},
		Reasons: t.reasons,
		Link:    environmentLink(env.ID),
	}

	if t.degraded {
		ev.Type = notify.EventStatusDegraded
		ev.Level = notify.LevelWarning
		ev.DedupKey = fmt.Sprintf("environment.change-status.%d", env.ID)
		// The hourly limit applies per status: turning red right after
		// turning yellow is news.
		ev.DeliveryDedupKey = ev.DedupKey + "." + t.newStatus
		ev.TitleKey = "notification.statusDegraded.title"
		ev.MessageKey = "notification.statusDegraded.message"
		if t.newProblems != nil {
			describeNewProblems(&ev, env.ID, t.newProblems)
			ev.DeliveryDedupKey = ""
		}
	} else {
		ev.Type = notify.EventStatusRecovered
		ev.DedupKey = fmt.Sprintf("environment.recover-status.%d", env.ID)
		ev.TitleKey = "notification.statusRecovered.title"
		ev.MessageKey = "notification.statusRecovered.message"
	}

	// environmentRecipients logs a failed lookup. The destinations still get
	// the event, so a broken subscriber query does not silence webhooks.
	result := h.notifier.Dispatch(ctx, ev, recipientsOrNone(h.environmentRecipients(ctx, env)))

	// A message that the hourly limit held back, or that failed, announced
	// nothing: these checks may still come up as new problems.
	if result.Skipped == 0 && result.Failed == 0 {
		h.markRedChecksAnnounced(ctx, env.ID, t.redChecks)
	}
}

// carryOverChecks returns the previously persisted checks that belong to a
// check group the current run could not evaluate and that the run did not
// re-report.
//
// A source is only reported unavailable when its data was unreachable, so its
// findings are unknown rather than resolved. Dropping them would flip the
// environment to green and mail out a recovery, then flip it back on the next
// successful scrape — one upstream hiccup, two misleading emails.
func carryOverChecks(oldChecks []queries.EnvironmentCheck, newChecks []checker.Check, unavailable []checker.UnavailableSource) []checker.Check {
	if len(oldChecks) == 0 || len(unavailable) == 0 {
		return nil
	}

	reported := make(map[string]bool, len(newChecks))
	for _, c := range newChecks {
		reported[c.ID] = true
	}

	unevaluated := func(c queries.EnvironmentCheck) bool {
		for _, u := range unavailable {
			if u.Owns(c.Source, c.CheckID) {
				return true
			}
		}
		return false
	}

	carried := make([]checker.Check, 0, len(oldChecks))
	for _, c := range oldChecks {
		if !unevaluated(c) || reported[c.CheckID] {
			continue
		}
		link := ""
		if c.Link != nil {
			link = *c.Link
		}
		// Rows written before checks moved to translation keys carry only the
		// rendered English message; fall back to it the way computeStatusReasons
		// does, so a carry-over never blanks a check's text.
		messageKey := c.Message
		if c.MessageKey != nil {
			messageKey = *c.MessageKey
		}
		carried = append(carried, checker.Check{
			ID:            c.CheckID,
			Level:         checker.Status(c.Level),
			MessageKey:    messageKey,
			MessageParams: decodeParams(c.Params),
			Source:        c.Source,
			Link:          link,
		})
	}
	return carried
}

// checkWeight orders check levels for comparison (higher is worse).
func checkWeight(level string) int {
	switch level {
	case "red":
		return 3
	case "yellow":
		return 2
	default:
		return 1
	}
}

// computeStatusReasons returns the checks responsible for a status transition:
// the checks that worsened (degradation) or improved (recovery).
func computeStatusReasons(oldChecks []queries.EnvironmentCheck, newChecks []checker.Check, degraded bool) []notify.StatusReason {
	reasons := []notify.StatusReason{}

	if degraded {
		oldLevel := make(map[string]string, len(oldChecks))
		for _, c := range oldChecks {
			oldLevel[c.CheckID] = c.Level
		}
		for _, c := range newChecks {
			prev := oldLevel[c.ID]
			if prev == "" {
				prev = "green"
			}
			if string(c.Level) != "green" && checkWeight(string(c.Level)) > checkWeight(prev) {
				reasons = append(reasons, notify.StatusReason{
					Level:  string(c.Level),
					Key:    c.MessageKey,
					Params: c.MessageParams,
					Source: c.Source,
				})
			}
		}
		return reasons
	}

	newLevel := make(map[string]string, len(newChecks))
	for _, c := range newChecks {
		newLevel[c.ID] = string(c.Level)
	}
	for _, c := range oldChecks {
		next := newLevel[c.CheckID]
		if next == "" {
			next = "green"
		}
		if c.Level != "green" && checkWeight(c.Level) > checkWeight(next) {
			key := c.Message
			if c.MessageKey != nil {
				key = *c.MessageKey
			}
			reasons = append(reasons, notify.StatusReason{
				Level:  c.Level,
				Key:    key,
				Params: decodeParams(c.Params),
				Source: c.Source,
			})
		}
	}
	return reasons
}

func decodeParams(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var params map[string]any
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil
	}
	return params
}

// Scrape failure notifications live in issues.go: auth/config failures and
// per-dataset fetch failures all become classified scrape issues there.
