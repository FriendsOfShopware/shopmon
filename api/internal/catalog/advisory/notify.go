package advisory

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/notify"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/checker"
	"github.com/friendsofshopware/shopmon/api/internal/version"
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

// finding is an open advisory in one package of one environment.
type finding struct {
	row queries.ListUntoldEnvironmentAdvisoriesRow
	// severity is the rating people see: an admin's, else the published one.
	severity string
	urgent   bool
	plugin   checker.PluginResolution
}

// told is the unit that people are told about.
type told struct {
	environmentID int32
	advisoryID    string
}

func (f finding) told() told {
	return told{f.row.EnvironmentID, f.row.AdvisoryID}
}

func (f finding) shop() string {
	if f.row.ShopName != "" {
		return f.row.ShopName + " · " + f.row.EnvironmentName
	}
	return f.row.EnvironmentName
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
	findings, err := s.loadFindings(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, orgID := range slices.Sorted(maps.Keys(findings)) {
		var urgent, routine []finding
		for _, f := range findings[orgID] {
			switch {
			case f.urgent:
				urgent = append(urgent, f)
			case !f.row.ToldRoutine && !f.row.ToldSummary:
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

	findings, err := s.loadFindings(ctx)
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
		open := slices.DeleteFunc(findings[orgID], func(f finding) bool { return f.urgent || f.row.ToldSummary })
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

// loadFindings returns the advisories per organization that somebody may have
// to be told about. It leaves out what the shop ignores and what its security
// plugin fixes. Neither is marked, so it comes back when that changes.
func (s *Service) loadFindings(ctx context.Context) (map[string][]finding, error) {
	rows, err := s.queries.ListUntoldEnvironmentAdvisories(ctx)
	if err != nil {
		return nil, fmt.Errorf("list untold advisories: %w", err)
	}
	// Without the plugin's fixes every advisory would look open. A late alert
	// is better than a wrong one, and the next pass is an hour away.
	fixes, err := s.loadPluginFixes(ctx)
	if err != nil {
		return nil, err
	}

	ignores := make(map[int32][]string)
	out := make(map[string][]finding)
	for _, row := range rows {
		ignored, ok := ignores[row.EnvironmentID]
		if !ok && len(row.Ignores) > 0 {
			if err := json.Unmarshal(row.Ignores, &ignored); err != nil {
				slog.ErrorContext(ctx, "failed to unmarshal environment ignores", "environmentId", row.EnvironmentID, "error", err)
			}
		}
		ignores[row.EnvironmentID] = ignored
		if slices.Contains(ignored, checker.SecurityCheckID(deref(row.Cve), deref(row.GhsaID), row.AdvisoryID)) {
			continue
		}

		f := finding{row: row, severity: deref(row.Severity)}
		if override := strings.TrimSpace(deref(row.SeverityOverride)); override != "" {
			f.severity = override
		}
		f.severity = strings.ToLower(strings.TrimSpace(f.severity))
		f.plugin = fixes.Resolve(deref(row.GhsaID), row.PackageName, row.ShopwareVersion, &checker.Extension{
			Name: "SwagPlatformSecurity", Version: row.PluginVersion, Active: row.PluginActive, Installed: row.PluginActive,
		})
		if f.plugin.State == checker.CoverageCovered {
			continue
		}
		f.urgent = checker.IsUrgentAdvisory(f.severity, row.PackageName)
		out[row.OrganizationID] = append(out[row.OrganizationID], f)
	}

	// An advisory is told as a whole: where it is urgent for Shopware, the
	// library it also affects in that shop belongs into the same alert.
	for _, findings := range out {
		urgent := make(map[told]bool)
		for _, f := range findings {
			if f.urgent {
				urgent[f.told()] = true
			}
		}
		for i := range findings {
			findings[i].urgent = urgent[findings[i].told()]
		}
	}
	return out, nil
}

func (s *Service) loadPluginFixes(ctx context.Context) (checker.PluginFixes, error) {
	rows, err := s.queries.ListSecurityPluginFixes(ctx)
	if err != nil {
		return checker.PluginFixes{}, fmt.Errorf("list security plugin fixes: %w", err)
	}
	branches, err := s.queries.ListSecurityPluginCoverage(ctx)
	if err != nil {
		return checker.PluginFixes{}, fmt.Errorf("list security plugin coverage: %w", err)
	}
	fixes := make([]checker.PluginFix, 0, len(rows))
	for _, row := range rows {
		fixes = append(fixes, checker.PluginFix{GhsaID: row.GhsaID, Branch: row.PluginBranch, PluginVersion: row.PluginVersion})
	}
	coverage := make(checker.PluginCoverage, len(branches))
	for _, row := range branches {
		coverage[row.PluginBranch] = int(row.GhsaCount)
	}
	return checker.NewPluginFixes(fixes, coverage), nil
}

// notifyOrganization sends one message about the findings to everybody who
// wants it and records them as told. build gets the findings in the
// environments one person or channel covers.
func (s *Service) notifyOrganization(
	ctx context.Context, orgID string, eventType notify.EventType, kind string,
	findings []finding, build func([]finding) notify.Event,
) error {
	if len(findings) == 0 {
		return nil
	}

	byEnvironment := make(map[int32][]finding)
	for _, f := range findings {
		byEnvironment[f.row.EnvironmentID] = append(byEnvironment[f.row.EnvironmentID], f)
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
	pending := func(target string, ids []int32) []finding {
		var open []finding
		for _, id := range ids {
			for _, f := range byEnvironment[id] {
				if !delivered[delivery{target, f.told()}] {
					open = append(open, f)
				}
			}
		}
		return open
	}
	reached := make(map[string][]finding)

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
func toldPairs(findings []finding) (environmentIDs []int32, advisoryIDs []string) {
	for _, f := range findings {
		environmentIDs = append(environmentIDs, f.row.EnvironmentID)
		advisoryIDs = append(advisoryIDs, f.row.AdvisoryID)
	}
	return environmentIDs, advisoryIDs
}

// findingsKey identifies a set of findings.
func findingsKey(findings []finding) string {
	keys := make([]string, 0, len(findings))
	for _, f := range findings {
		keys = append(keys, strconv.Itoa(int(f.row.EnvironmentID))+":"+f.row.AdvisoryID)
	}
	slices.Sort(keys)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(slices.Compact(keys), "\x00"))))
}

// advisoryEvent builds the message that names each advisory, once per package
// because shops may have different ones of them.
func advisoryEvent(key string) func([]finding) notify.Event {
	return func(findings []finding) notify.Event {
		advisories := groupBy(findings, func(f finding) string { return f.row.AdvisoryID })
		groups := groupBy(findings, func(f finding) string { return f.row.AdvisoryID + " " + f.row.PackageName })
		slices.SortStableFunc(groups, func(a, b []finding) int {
			return cmp.Or(compareSeverity(a[0].severity, b[0].severity), cmp.Compare(a[0].row.AdvisoryID, b[0].row.AdvisoryID))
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
		ev.Reasons = capLines(groups, func(group []finding) notify.StatusReason {
			return advisoryLine(group, len(shops) > 1)
		})
		return ev
	}
}

// advisoryLine names one advisory and, when the message covers several shops,
// the ones it affects.
func advisoryLine(group []finding, nameShops bool) notify.StatusReason {
	f := group[0]
	params := map[string]any{
		"title":            f.row.Title,
		"id":               advisoryPublicID(f.row.Cve, f.row.GhsaID, f.row.AdvisoryID),
		"severity":         displaySeverity(f.severity),
		"package":          f.row.PackageName,
		"installedVersion": f.row.InstalledVersion,
	}
	key := "check.security.advisoryAlert"
	if f.row.Origin == "shopmon" {
		// A Shopmon early warning is not an official CVE yet, and the message
		// has to say so like the UI does.
		key += "Shopmon"
	}
	if nameShops {
		key = strings.Replace(key, "advisoryAlert", "advisoryAlertShops", 1)
		params["shops"] = nameList(shopNames(group))
	} else if fix := recommendedFix(f.row.RecommendedUpgrade, f.row.FirstPatchedVersions, f.row.InstalledVersion); fix != "" {
		params["current"], params["recommended"] = f.row.InstalledVersion, fix
	}
	return notify.StatusReason{Level: severityLevel(f.urgent), Key: key, Params: params, Source: "security"}
}

// summaryEvent builds the weekly message, which names the updates.
func summaryEvent(organization string) func([]finding) notify.Event {
	return func(findings []finding) notify.Event {
		advisories := groupBy(findings, func(f finding) string { return f.row.AdvisoryID })
		updates := groupUpdates(findings)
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

// groupUpdates groups findings by the update that closes them, the worst and
// largest first. Other release lines need another version and stay apart.
func groupUpdates(findings []finding) [][]finding {
	groups := groupBy(findings, func(f finding) string {
		subject, line := updateSubject(f)
		return subject + " " + line
	})
	worst := func(group []finding) string {
		return slices.MinFunc(group, func(a, b finding) int { return compareSeverity(a.severity, b.severity) }).severity
	}
	slices.SortStableFunc(groups, func(a, b []finding) int {
		return cmp.Or(compareSeverity(worst(a), worst(b)), cmp.Compare(len(b), len(a)), cmp.Compare(a[0].row.PackageName, b[0].row.PackageName))
	})
	return groups
}

// updateSubject is what has to be updated, and the release line it is on.
func updateSubject(f finding) (subject, line string) {
	parts := strings.Split(strings.TrimPrefix(f.row.InstalledVersion, "v"), ".")
	switch {
	case checker.IsShopwarePackage(f.row.PackageName):
		// The plugin is the smaller step where it has the fix.
		if f.plugin.RequiredVersion != "" {
			return "SwagPlatformSecurity", f.plugin.RequiredVersion[:strings.IndexByte(f.plugin.RequiredVersion+".", '.')]
		}
		return "Shopware", strings.Join(parts[:min(2, len(parts))], ".")
	case f.row.PackageName == "php" || f.row.PackageName == "mysql" || f.row.PackageName == "mariadb":
		return f.row.PackageName, strings.Join(parts[:min(2, len(parts))], ".")
	default:
		return f.row.PackageName, parts[0]
	}
}

// updateTarget is the version that closes all findings of a group, or empty
// when that is not known for each of them.
func updateTarget(group []finding) string {
	subject, line := updateSubject(group[0])
	if subject == "SwagPlatformSecurity" || subject == "Shopware" {
		target := ""
		for _, f := range group {
			fix := f.plugin.RequiredVersion
			if subject == "Shopware" {
				fix = patchedVersion(f.row.FirstPatchedVersions, line)
			}
			if fix == "" {
				return ""
			}
			if target == "" || version.Compare(fix, target) > 0 {
				target = fix
			}
		}
		// GitHub's version is the lowest of all Shopware packages, and a later
		// advisory can affect it again.
		if subject == "Shopware" && slices.ContainsFunc(group, func(f finding) bool {
			affected, err := version.Satisfies(target, f.row.AffectedVersions)
			return affected || err != nil
		}) {
			return ""
		}
		return target
	}
	installed, affected := "", make([]string, 0, len(group))
	for _, f := range group {
		affected = append(affected, f.row.AffectedVersions)
		if installed == "" || version.Compare(f.row.InstalledVersion, installed) > 0 {
			installed = f.row.InstalledVersion
		}
	}
	return version.FirstFixed(installed, affected, strings.Count(line, ".")+1)
}

func updateLine(group []finding) notify.StatusReason {
	subject, line := updateSubject(group[0])
	worst := slices.MinFunc(group, func(a, b finding) int { return compareSeverity(a.severity, b.severity) })
	params := map[string]any{
		"subject":  subject,
		"line":     line,
		"count":    len(groupBy(group, func(f finding) string { return f.row.AdvisoryID })),
		"severity": displaySeverity(worst.severity),
		"shops":    nameList(shopNames(group)),
	}
	key := "check.security.advisoryUpdateUnknown"
	if target := updateTarget(group); target != "" {
		key = "check.security.advisoryUpdate"
		params["target"] = target
	}
	return notify.StatusReason{Level: "yellow", Key: key, Params: params, Source: "security"}
}

// capLines renders the first groups and counts the rest in a last line.
func capLines(groups [][]finding, line func([]finding) notify.StatusReason) []notify.StatusReason {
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
func advisoriesLink(findings []finding, advisories [][]finding) notify.Link {
	if len(advisories) == 1 {
		return notify.Link{Name: "account.advisories.detail", Params: map[string]string{"id": findings[0].row.AdvisoryID}}
	}
	id := findings[0].row.EnvironmentID
	if slices.ContainsFunc(findings, func(f finding) bool { return f.row.EnvironmentID != id }) {
		return notify.Link{Name: "account.advisories.list", Params: map[string]string{}}
	}
	return notify.Link{Name: "account.environments.detail", Params: map[string]string{"environmentId": strconv.Itoa(int(id))}}
}

// groupBy collects findings with the same key, in order of appearance.
func groupBy(findings []finding, key func(finding) string) [][]finding {
	index := make(map[string]int)
	var groups [][]finding
	for _, f := range findings {
		k := key(f)
		i, ok := index[k]
		if !ok {
			i = len(groups)
			index[k] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], f)
	}
	return groups
}

// shopNames lists the environments of the findings, each once.
func shopNames(findings []finding) []string {
	var names []string
	for _, group := range groupBy(findings, func(f finding) string { return strconv.Itoa(int(f.row.EnvironmentID)) }) {
		names = append(names, group[0].shop())
	}
	return names
}

func nameList(names []string) string {
	if len(names) <= maxNamedShops {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:maxNamedShops], ", ") + fmt.Sprintf(" (+%d)", len(names)-maxNamedShops)
}

func compareSeverity(a, b string) int {
	order := []string{"critical", "high", "medium", "low", "none"}
	rank := func(severity string) int {
		if i := slices.Index(order, severity); i >= 0 {
			return i
		}
		return len(order)
	}
	return cmp.Compare(rank(a), rank(b))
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

// patchedVersion returns GitHub's first patched version for a release line.
func patchedVersion(raw json.RawMessage, line string) string {
	var byLine map[string]string
	if len(raw) == 0 {
		return ""
	}
	if err := json.Unmarshal(raw, &byLine); err != nil {
		slog.Warn("failed to unmarshal first patched versions", "error", err)
		return ""
	}
	return strings.TrimSpace(byLine[line])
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
