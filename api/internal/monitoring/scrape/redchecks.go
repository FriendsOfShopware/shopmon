package scrape

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/checker"
)

// redCheckQuietPeriod is how long a check that turned red is not announced
// again, so a check that keeps changing doesn't alert every hour.
const redCheckQuietPeriod = 24 * time.Hour

// newProblems describes checks that turned red while the environment already
// was red. The status stays the same, so no status change tells people.
type newProblems struct {
	// checks are the ones to notify about. Checks with an alert of their own
	// are only on the timeline.
	checks []checker.Check
	// stillOpen counts the other red checks.
	stillOpen int
}

func redCheckLockKey(environmentID int32, checkID string) string {
	return fmt.Sprintf("environment.red-check.%d.%s", environmentID, checkID)
}

func redCheckQuietUntil() pgtype.Timestamp {
	return pgtype.Timestamp{Time: time.Now().UTC().Add(redCheckQuietPeriod), Valid: true}
}

// markRedChecksAnnounced starts the quiet period of checks that a status change
// announced. One that is still running starts over.
func (h *Service) markRedChecksAnnounced(ctx context.Context, environmentID int32, checkIDs []string) {
	for _, id := range checkIDs {
		key := redCheckLockKey(environmentID, id)
		err := h.queries.ReleaseLock(ctx, key)
		if err == nil {
			err = h.queries.AcquireLock(ctx, queries.AcquireLockParams{Key: key, Expires: redCheckQuietUntil()})
		}
		if err != nil {
			slog.WarnContext(ctx, "failed to record announced red check", "environmentId", environmentID, "checkId", id, "error", err)
		}
	}
}

// newRedChecks returns the checks that are red now and were not before. The
// uptime loop reports outages itself.
func newRedChecks(oldChecks []queries.EnvironmentCheck, newChecks []checker.Check, ignores []string) []checker.Check {
	wasRed := make(map[string]bool, len(oldChecks))
	for _, c := range oldChecks {
		wasRed[c.CheckID] = c.Level == string(checker.StatusRed)
	}
	var out []checker.Check
	for _, c := range newChecks {
		if c.Level == checker.StatusRed && c.Source != checker.SourceUptime && !wasRed[c.ID] && !slices.Contains(ignores, c.ID) {
			out = append(out, c)
		}
	}
	return out
}

// detectNewProblems turns checks that became red on an already red environment
// into a transition from red to red. It runs after this scrape's advisory
// matches are stored, because those tell which advisories alert on their own.
func detectNewProblems(ctx context.Context, q *queries.Queries, environmentID int32, res *scrapeResult) error {
	d := res.decision
	if res.status != string(checker.StatusRed) {
		return nil
	}
	turnedRed := newRedChecks(d.storedChecks, res.checks, d.ignores)
	if res.transition != nil {
		for _, c := range turnedRed {
			res.transition.redChecks = append(res.transition.redChecks, c.ID)
		}
		return nil
	}

	var fresh []checker.Check
	for _, c := range turnedRed {
		_, err := q.AcquireLockIfFree(ctx, queries.AcquireLockIfFreeParams{
			Key:     redCheckLockKey(environmentID, c.ID),
			Expires: redCheckQuietUntil(),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("mark red check %s: %w", c.ID, err)
		}
		fresh = append(fresh, c)
	}
	if len(fresh) == 0 {
		return nil
	}

	matches, err := q.GetEnvironmentAdvisoryMatches(ctx, environmentID)
	if err != nil {
		return fmt.Errorf("list advisory matches: %w", err)
	}
	matched := make(map[string]bool, len(matches))
	for _, m := range matches {
		matched[m.AdvisoryID] = true
	}

	problems := &newProblems{}
	for _, c := range fresh {
		if !hasOwnAlert(c, matched) {
			problems.checks = append(problems.checks, c)
		}
	}
	for _, c := range res.checks {
		if c.Level == checker.StatusRed && !slices.Contains(d.ignores, c.ID) {
			problems.stillOpen++
		}
	}
	problems.stillOpen -= len(problems.checks)

	res.transition = &statusTransition{
		oldStatus:   res.status,
		newStatus:   res.status,
		reasons:     statusReasons(fresh),
		degraded:    true,
		silent:      len(problems.checks) == 0,
		newProblems: problems,
	}
	d.transition = res.transition
	return nil
}

// hasOwnAlert reports whether another notification covers the check. Advisories
// only have one when they match the stored package list: a shop without a list
// is judged by its Shopware version alone.
func hasOwnAlert(c checker.Check, matchedAdvisories map[string]bool) bool {
	if c.Source == checker.SourceAccounts {
		return true
	}
	id, _ := c.MessageParams["id"].(string)
	return c.Source == checker.SourceSecurity && matchedAdvisories[id]
}

func statusReasons(checks []checker.Check) []notify.StatusReason {
	reasons := make([]notify.StatusReason, 0, len(checks))
	for _, c := range checks {
		reasons = append(reasons, notify.StatusReason{
			Level:  string(c.Level),
			Key:    c.MessageKey,
			Params: c.MessageParams,
			Source: c.Source,
		})
	}
	return reasons
}

// describeNewProblems words the event for checks that turned red on an already
// red environment.
func describeNewProblems(ev *notify.Event, environmentID int32, p *newProblems) {
	ids := make([]string, 0, len(p.checks))
	for _, c := range p.checks {
		ids = append(ids, c.ID)
	}
	slices.Sort(ids)
	// Keyed by the checks, so neither the hourly email limit nor the inbox
	// mixes up different problems.
	ev.DedupKey = fmt.Sprintf("environment.new-problems.%d.%x", environmentID, sha256.Sum256([]byte(strings.Join(ids, "\x00"))))
	ev.Reasons = statusReasons(p.checks)
	ev.Params["count"] = len(p.checks)
	ev.Params["open"] = strconv.Itoa(p.stillOpen)

	ev.TitleKey = "notification.newProblems.title"
	ev.EmailSubjectKey = "email.newProblems.subject"
	if len(p.checks) == 1 {
		ev.TitleKey = "notification.newProblems.titleOne"
		ev.EmailSubjectKey = "email.newProblems.subjectOne"
	}
	ev.MessageKey = "notification.newProblems.message"
	if p.stillOpen == 0 {
		ev.MessageKey = "notification.newProblems.messageOnly"
	}
}
