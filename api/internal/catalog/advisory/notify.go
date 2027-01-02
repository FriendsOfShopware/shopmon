package advisory

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/exposure"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
)

const (
	// maxNotifiedLines caps how many advisories or updates one message names.
	// A last line counts the rest, so a large burst stays readable.
	maxNotifiedLines = 10
	// maxNamedShops caps how many shops one line names.
	maxNamedShops = 3
)

// Kinds of environment_advisory_notified: what people were told.
const (
	toldUrgent  = "urgent"
	toldRoutine = "routine"
	toldSummary = "summary"
)

// told is the unit that people are told about.
type told struct {
	environmentID int32
	advisoryID    string
}

func toldOf(f exposure.Finding) told {
	return told{f.Row.EnvironmentID, f.Row.AdvisoryID}
}

func shopOf(f exposure.Finding) string {
	if f.Row.ShopName != "" {
		return f.Row.ShopName + " · " + f.Row.EnvironmentName
	}
	return f.Row.EnvironmentName
}

// notifyNewAdvisories tells people about advisories that have just started
// matching their environments: about urgent ones always, about the others
// where somebody asked for that. SendSummary covers the rest.
//
// One message per organization and sync, never one per advisory or
// environment: Shopware publishes several advisories together, and they hit
// every shop at once.
//
// Whatever fails here stays unmarked, so the next pass retries it.
func (s *Service) notifyNewAdvisories(ctx context.Context) error {
	if s.notifier == nil {
		return nil
	}
	findings, err := s.untoldFindings(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, orgID := range slices.Sorted(maps.Keys(findings)) {
		var urgent, routine []exposure.Finding
		for _, f := range findings[orgID] {
			switch {
			case f.Urgent:
				urgent = append(urgent, f)
			case !f.Row.ToldRoutine && !f.Row.ToldSummary:
				routine = append(routine, f)
			}
		}
		errs = append(errs,
			s.notifyOrganization(ctx, orgID, notify.EventAdvisoryDetected, toldUrgent, urgent, advisoryEvent("notification.advisoryUrgent")),
			s.notifyOrganization(ctx, orgID, notify.EventAdvisoryRoutine, toldRoutine, routine, advisoryEvent("notification.advisoryRoutine")),
		)
	}
	return errors.Join(errs...)
}

// SendSummary sends every organization the advisories that were not urgent and
// came up since its last summary, as a list of updates. Organizations without
// new ones, or that got a summary in the last days, get nothing.
func (s *Service) SendSummary(ctx context.Context) error {
	ctx, span := tracer.Start(ctx, "shopware.advisory.summary")
	defer span.End()
	if s.notifier == nil {
		return nil
	}

	findings, err := s.untoldFindings(ctx)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	sent, err := s.queries.ListOrganizationsWithRecentAdvisorySummary(ctx)
	if err != nil {
		err = fmt.Errorf("list sent summaries: %w", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	var errs []error
	for _, orgID := range slices.Sorted(maps.Keys(findings)) {
		if slices.Contains(sent, orgID) {
			continue
		}
		open := slices.DeleteFunc(findings[orgID], func(f exposure.Finding) bool { return f.Urgent || f.Row.ToldSummary })
		if len(open) == 0 {
			continue
		}
		org, err := s.queries.GetOrganizationByID(ctx, orgID)
		if err != nil {
			errs = append(errs, fmt.Errorf("load organization %s: %w", orgID, err))
			continue
		}
		errs = append(errs, s.notifyOrganization(ctx, orgID, notify.EventAdvisorySummary, toldSummary, open, summaryEvent(org.Name)))
	}
	span.SetAttributes(attribute.Int("advisories.organizations", len(findings)))
	if err := errors.Join(errs...); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	return nil
}

// untoldFindings returns the advisories per organization that somebody may have
// to be told about. It leaves out what the shop ignores and what its security
// plugin fixes. Neither is marked, so it comes back when that changes.
func (s *Service) untoldFindings(ctx context.Context) (map[string][]exposure.Finding, error) {
	open, _, err := exposure.Load(ctx, s.queries, queries.ListOpenEnvironmentAdvisoriesParams{OnlyUntold: true})
	if err != nil {
		return nil, err
	}
	out := make(map[string][]exposure.Finding)
	for _, f := range open {
		out[f.Row.OrganizationID] = append(out[f.Row.OrganizationID], f)
	}
	return out, nil
}

// notifyOrganization sends one message about the findings to everybody who
// wants it and records them as told. build gets the findings in the
// environments one person or channel covers.
func (s *Service) notifyOrganization(
	ctx context.Context, orgID string, eventType notify.EventType, kind string,
	findings []exposure.Finding, build func([]exposure.Finding) notify.Event,
) error {
	if len(findings) == 0 {
		return nil
	}

	byEnvironment := make(map[int32][]exposure.Finding)
	for _, f := range findings {
		byEnvironment[f.Row.EnvironmentID] = append(byEnvironment[f.Row.EnvironmentID], f)
	}
	environmentIDs := slices.Sorted(maps.Keys(byEnvironment))

	// A failed lookup must not keep the others or the shared channels from
	// the alert, but leaves it unmarked. Nobody watching is fine: the shared
	// channels don't depend on it, and there is nobody to tell later.
	var errs []error
	recipients := make(map[int32][]notify.Recipient, len(environmentIDs))
	for _, environmentID := range environmentIDs {
		subscribers, err := s.queries.GetEnvironmentNotificationSubscribers(ctx, queries.GetEnvironmentNotificationSubscribersParams{
			OrganizationID: orgID,
			EnvironmentID:  strconv.Itoa(int(environmentID)),
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("load subscribers of environment %d: %w", environmentID, err))
			continue
		}
		for _, u := range subscribers {
			recipients[environmentID] = append(recipients[environmentID], notify.Recipient{ID: u.ID, Name: u.Name, Email: u.Email, Locale: u.Locale})
		}
	}

	// Who got a message that failed for others. Without this, one broken
	// webhook would repeat every alert for everybody.
	deliveries, err := s.queries.ListAdvisoryDeliveries(ctx, queries.ListAdvisoryDeliveriesParams{OrganizationID: orgID, Kind: kind})
	if err != nil {
		return fmt.Errorf("list advisory deliveries: %w", err)
	}
	type delivery struct {
		target string
		told   told
	}
	delivered := make(map[delivery]bool, len(deliveries))
	for _, d := range deliveries {
		delivered[delivery{d.Target, told{d.EnvironmentID, d.AdvisoryID}}] = true
	}
	pending := func(target string, ids []int32) []exposure.Finding {
		var open []exposure.Finding
		for _, id := range ids {
			for _, f := range byEnvironment[id] {
				if !delivered[delivery{target, toldOf(f)}] {
					open = append(open, f)
				}
			}
		}
		return open
	}
	reached := make(map[string][]exposure.Finding)

	res := s.notifier.DispatchGrouped(ctx, notify.GroupedEvent{
		Type: eventType, OrgID: orgID, EnvironmentIDs: environmentIDs, Recipients: recipients,
		Build: func(target string, ids []int32) (notify.Event, bool) {
			covered := pending(target, ids)
			if len(covered) == 0 {
				return notify.Event{}, false
			}
			ev := build(covered)
			ev.Type, ev.OrgID = eventType, orgID
			ev.Level = notify.LevelWarning
			ev.ScopeType, ev.ScopeID = notify.ScopeOrganization, orgID
			ev.DedupKey = string(eventType) + ":" + orgID + ":" + findingsKey(covered)
			// Lets the notification go when somebody leaves the organization.
			ev.Params["organizationId"] = orgID
			return ev, true
		},
		Delivered: func(target string, ids []int32) { reached[target] = pending(target, ids) },
	})
	if res.Failed > 0 {
		errs = append(errs, fmt.Errorf("%d of %d deliveries failed", res.Failed, res.Failed+res.Delivered+res.Skipped))
	}
	if len(errs) > 0 {
		for target, got := range reached {
			environments, advisories := toldPairs(got)
			if err := s.queries.RecordAdvisoryDeliveries(ctx, queries.RecordAdvisoryDeliveriesParams{
				EnvironmentIds: environments, AdvisoryIds: advisories, Kind: kind, Target: target,
			}); err != nil {
				errs = append(errs, fmt.Errorf("record advisory deliveries: %w", err))
			}
		}
		return fmt.Errorf("send %s for organization %s: %w", eventType, orgID, errors.Join(errs...))
	}

	environments, advisories := toldPairs(findings)
	if err := s.queries.MarkEnvironmentAdvisoriesNotified(ctx, queries.MarkEnvironmentAdvisoriesNotifiedParams{
		EnvironmentIds: environments, AdvisoryIds: advisories, Kind: kind,
	}); err != nil {
		return fmt.Errorf("record advisories of organization %s as told: %w", orgID, err)
	}
	return nil
}

// toldPairs lists what the findings are about as two parallel lists.
func toldPairs(findings []exposure.Finding) (environmentIDs []int32, advisoryIDs []string) {
	for _, f := range findings {
		environmentIDs = append(environmentIDs, f.Row.EnvironmentID)
		advisoryIDs = append(advisoryIDs, f.Row.AdvisoryID)
	}
	return environmentIDs, advisoryIDs
}

// findingsKey identifies a set of findings.
func findingsKey(findings []exposure.Finding) string {
	keys := make([]string, 0, len(findings))
	for _, f := range findings {
		keys = append(keys, strconv.Itoa(int(f.Row.EnvironmentID))+":"+f.Row.AdvisoryID)
	}
	slices.Sort(keys)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(slices.Compact(keys), "\x00"))))
}

// advisoryEvent builds the message that names each advisory, once per package
// because shops may have different ones of them.
func advisoryEvent(key string) func([]exposure.Finding) notify.Event {
	return func(findings []exposure.Finding) notify.Event {
		advisories := exposure.GroupBy(findings, func(f exposure.Finding) string { return f.Row.AdvisoryID })
		groups := exposure.GroupBy(findings, func(f exposure.Finding) string { return f.Row.AdvisoryID + " " + f.Row.PackageName })
		slices.SortStableFunc(groups, func(a, b []exposure.Finding) int {
			return cmp.Or(exposure.CompareSeverity(a[0].Severity, b[0].Severity), cmp.Compare(a[0].Row.AdvisoryID, b[0].Row.AdvisoryID))
		})
		shops := shopNames(findings)

		ev := notify.Event{
			TitleKey:   key + ".title",
			MessageKey: key + ".message",
			Params:     map[string]any{"name": shops[0], "count": len(advisories), "environments": len(shops)},
			Link:       advisoriesLink(findings, advisories),
		}
		if len(shops) > 1 {
			ev.TitleKey = key + ".titleShops"
			ev.EmailIntroKey = "email.advisoryIntro"
		}
		ev.Reasons = capLines(groups, func(group []exposure.Finding) notify.StatusReason {
			return advisoryLine(group, len(shops) > 1)
		})
		return ev
	}
}

// advisoryLine names one advisory and, when the message covers several shops,
// the ones it affects.
func advisoryLine(group []exposure.Finding, nameShops bool) notify.StatusReason {
	f := group[0]
	params := map[string]any{
		"title":            f.Row.Title,
		"id":               advisoryPublicID(f.Row.Cve, f.Row.GhsaID, f.Row.AdvisoryID),
		"severity":         displaySeverity(f.Severity),
		"package":          f.Row.PackageName,
		"installedVersion": f.Row.InstalledVersion,
	}
	key := "check.security.advisoryAlert"
	if f.Row.Origin == "shopmon" {
		// A Shopmon early warning is not an official CVE yet, and the message
		// has to say so like the UI does.
		key += "Shopmon"
	}
	if nameShops {
		key = strings.Replace(key, "advisoryAlert", "advisoryAlertShops", 1)
		params["shops"] = nameList(shopNames(group))
	} else if fix := recommendedFix(f.Row.RecommendedUpgrade, f.Row.FirstPatchedVersions, f.Row.InstalledVersion); fix != "" {
		params["current"], params["recommended"] = f.Row.InstalledVersion, fix
	}
	return notify.StatusReason{Level: severityLevel(f.Urgent), Key: key, Params: params, Source: "security"}
}

// summaryEvent builds the weekly message, which names the updates.
func summaryEvent(organization string) func([]exposure.Finding) notify.Event {
	return func(findings []exposure.Finding) notify.Event {
		advisories := exposure.GroupBy(findings, func(f exposure.Finding) string { return f.Row.AdvisoryID })
		updates := exposure.GroupUpdates(findings, exposure.SmallestUpdate)
		return notify.Event{
			TitleKey:      "notification.advisorySummary.title",
			MessageKey:    "notification.advisorySummary.message",
			EmailIntroKey: "email.advisorySummaryIntro",
			Params:        map[string]any{"name": organization, "count": len(advisories)},
			Link:          advisoriesLink(findings, advisories),
			Reasons:       capLines(updates, updateLine),
		}
	}
}

func updateLine(group []exposure.Finding) notify.StatusReason {
	update := exposure.SmallestUpdate(group[0])
	worst := slices.MinFunc(group, func(a, b exposure.Finding) int { return exposure.CompareSeverity(a.Severity, b.Severity) })
	params := map[string]any{
		"subject":  update.Subject,
		"line":     update.Line,
		"count":    len(exposure.GroupBy(group, func(f exposure.Finding) string { return f.Row.AdvisoryID })),
		"severity": displaySeverity(worst.Severity),
		"shops":    nameList(shopNames(group)),
	}
	key := "check.security.advisoryUpdateUnknown"
	target, needsShopware := exposure.Target(update, group)
	switch {
	case needsShopware:
		key = "check.security.advisoryUpdateShopware"
	case target != "":
		key = "check.security.advisoryUpdate"
		params["target"] = target
	}
	return notify.StatusReason{Level: "yellow", Key: key, Params: params, Source: "security"}
}

// capLines renders the first groups and counts the rest in a last line.
func capLines(groups [][]exposure.Finding, line func([]exposure.Finding) notify.StatusReason) []notify.StatusReason {
	lines := make([]notify.StatusReason, 0, min(len(groups), maxNotifiedLines+1))
	for _, group := range groups[:min(len(groups), maxNotifiedLines)] {
		lines = append(lines, line(group))
	}
	if more := len(groups) - maxNotifiedLines; more > 0 {
		lines = append(lines, notify.StatusReason{
			Level: "yellow", Key: "check.security.advisoryMore", Params: map[string]any{"count": more}, Source: "security",
		})
	}
	return lines
}

// advisoriesLink points at the one advisory or the one environment the
// message is about, else at the list of all advisories.
func advisoriesLink(findings []exposure.Finding, advisories [][]exposure.Finding) notify.Link {
	if len(advisories) == 1 {
		return notify.Link{Name: "account.advisories.detail", Params: map[string]string{"id": findings[0].Row.AdvisoryID}}
	}
	id := findings[0].Row.EnvironmentID
	if slices.ContainsFunc(findings, func(f exposure.Finding) bool { return f.Row.EnvironmentID != id }) {
		return notify.Link{Name: "account.advisories.list", Params: map[string]string{}}
	}
	return notify.Link{Name: "account.environments.detail", Params: map[string]string{"environmentId": strconv.Itoa(int(id))}}
}

// shopNames lists the environments of the findings, each once.
func shopNames(findings []exposure.Finding) []string {
	var names []string
	for _, group := range exposure.GroupBy(findings, func(f exposure.Finding) string { return strconv.Itoa(int(f.Row.EnvironmentID)) }) {
		names = append(names, shopOf(group[0]))
	}
	return names
}

func nameList(names []string) string {
	if len(names) <= maxNamedShops {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:maxNamedShops], ", ") + fmt.Sprintf(" (+%d)", len(names)-maxNamedShops)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// advisoryPublicID prefers the identifier an operator can look up: CVE, then
// GHSA, then the catalog's own id.
func advisoryPublicID(cve, ghsa *string, advisoryID string) string {
	return cmp.Or(strings.TrimSpace(deref(cve)), strings.TrimSpace(deref(ghsa)), advisoryID)
}

func displaySeverity(severity string) string {
	if severity == "" {
		return "Unknown"
	}
	return strings.ToUpper(severity[:1]) + severity[1:]
}

func severityLevel(urgent bool) string {
	if urgent {
		return "red"
	}
	return "yellow"
}

// recommendedFix is the least-disruptive upgrade we can name: an admin-set
// recommendation first, then the GitHub first-patched version for the
// installed Shopware line.
func recommendedFix(upgrade *string, patched json.RawMessage, installedVersion string) string {
	if fix := strings.TrimSpace(deref(upgrade)); fix != "" {
		return fix
	}
	if len(patched) == 0 {
		return ""
	}
	var byLine map[string]string
	if err := json.Unmarshal(patched, &byLine); err != nil || len(byLine) == 0 {
		return ""
	}
	if line := shopwareLine(installedVersion); line != "" {
		if v := strings.TrimSpace(byLine[line]); v != "" {
			return v
		}
	}
	best := ""
	for _, v := range byLine {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if best == "" || v < best {
			best = v
		}
	}
	return best
}
