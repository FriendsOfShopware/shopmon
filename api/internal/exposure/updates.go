package exposure

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/version"
)

// LoadUpdates lists the updates that close the open advisories in the shops of
// the organizations, those that can't wait first. It follows the same rules
// as the alerts, so a shop that got no alert has nothing urgent here.
func LoadUpdates(ctx context.Context, q *queries.Queries, organizationIDs []string) (api.AdvisoryUpdates, error) {
	result := api.AdvisoryUpdates{Updates: []api.AdvisoryUpdate{}, Protected: api.AdvisoryProtection{
		Advisories: []api.DashboardAdvisory{}, Shops: []api.AdvisoryUpdateShop{},
	}}
	if len(organizationIDs) == 0 {
		return result, nil
	}
	open, covered, err := Load(ctx, q, queries.ListOpenEnvironmentAdvisoriesParams{OrganizationIds: organizationIDs})
	if err != nil {
		return result, err
	}
	unknown, err := q.CountEnvironmentsWithoutPackages(ctx, organizationIDs)
	if err != nil {
		return result, fmt.Errorf("count environments without packages: %w", err)
	}

	result.AdvisoryCount = len(closedAdvisories(open))
	result.ShopsWithoutPackages = int(unknown)
	result.Protected.Advisories = closedAdvisories(covered)
	result.Protected.Shops = updateShops(covered)
	for _, group := range GroupUpdates(open, regularUpdate) {
		result.Updates = append(result.Updates, toUpdate(group))
	}
	// Shopware leads its group: it is the update people plan, and it often
	// brings newer libraries along.
	rank := func(u api.AdvisoryUpdate) int {
		switch {
		case u.Urgent && u.Subject == shopwareSubject:
			return 0
		case u.Urgent:
			return 1
		case u.Subject == shopwareSubject:
			return 2
		default:
			return 3
		}
	}
	slices.SortStableFunc(result.Updates, func(a, b api.AdvisoryUpdate) int { return cmp.Compare(rank(a), rank(b)) })
	return result, nil
}

func toUpdate(group []Finding) api.AdvisoryUpdate {
	u := regularUpdate(group[0])
	out := api.AdvisoryUpdate{
		Subject:    u.Subject,
		Line:       u.Line,
		Urgent:     slices.ContainsFunc(group, func(f Finding) bool { return f.Urgent }),
		Packages:   []string{},
		Advisories: closedAdvisories(group),
		Shops:      updateShops(group),
	}
	if target := Target(u, group); target != "" {
		out.TargetVersion = &target
	}
	if u.Subject != shopwareSubject && !isRuntime(u.Subject) {
		for _, f := range group {
			out.Packages = append(out.Packages, f.Row.PackageName)
		}
		slices.Sort(out.Packages)
		out.Packages = slices.Compact(out.Packages)
	}
	if u.Subject == shopwareSubject {
		out.Plugin = pluginAlternative(group)
	}
	return out
}

// pluginAlternative is the security plugin version that fixes advisories of a
// Shopware update too, for who can't update yet. It counts an advisory only if
// the plugin fixes it in every shop that the update is for.
func pluginAlternative(group []Finding) *api.AdvisoryPluginAlternative {
	var out api.AdvisoryPluginAlternative
	for _, findings := range GroupBy(group, func(f Finding) string { return f.Row.AdvisoryID }) {
		if slices.ContainsFunc(findings, func(f Finding) bool { return f.Plugin.RequiredVersion == "" }) {
			continue
		}
		out.AdvisoryCount++
		for _, f := range findings {
			if out.Version == "" || version.Compare(f.Plugin.RequiredVersion, out.Version) > 0 {
				out.Version = f.Plugin.RequiredVersion
			}
		}
	}
	if out.AdvisoryCount == 0 {
		return nil
	}
	return &out
}

// closedAdvisories lists the advisories of the findings once, the worst first.
func closedAdvisories(findings []Finding) []api.DashboardAdvisory {
	out := []api.DashboardAdvisory{}
	for _, group := range GroupBy(findings, func(f Finding) string { return f.Row.AdvisoryID }) {
		out = append(out, api.DashboardAdvisory{
			Id: group[0].Row.AdvisoryID, Title: group[0].Row.Title, Severity: group[0].Severity,
		})
	}
	slices.SortStableFunc(out, func(a, b api.DashboardAdvisory) int { return CompareSeverity(a.Severity, b.Severity) })
	return out
}

// updateShops lists the environments of the findings, the ones that are
// furthest behind first. Packages of one update can differ in their version,
// so each environment shows its oldest.
func updateShops(findings []Finding) []api.AdvisoryUpdateShop {
	out := []api.AdvisoryUpdateShop{}
	for _, group := range GroupBy(findings, func(f Finding) string { return fmt.Sprint(f.Row.EnvironmentID) }) {
		oldest := slices.MinFunc(group, func(a, b Finding) int {
			return version.Compare(a.Row.InstalledVersion, b.Row.InstalledVersion)
		}).Row
		out = append(out, api.AdvisoryUpdateShop{
			EnvironmentId: int(oldest.EnvironmentID), EnvironmentName: oldest.EnvironmentName,
			ShopId: int(oldest.ShopID), ShopName: oldest.ShopName, InstalledVersion: oldest.InstalledVersion,
		})
	}
	slices.SortStableFunc(out, func(a, b api.AdvisoryUpdateShop) int {
		return cmp.Or(
			version.Compare(a.InstalledVersion, b.InstalledVersion),
			cmp.Compare(a.ShopName, b.ShopName),
			cmp.Compare(a.EnvironmentName, b.EnvironmentName),
		)
	})
	return out
}
