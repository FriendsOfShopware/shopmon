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
	result := api.AdvisoryUpdates{Updates: []api.AdvisoryUpdate{}, Protected: []api.AdvisoryProtection{}}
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
	result.Protected = protections(open, covered)
	needsUpdate := make(map[match]bool)
	for _, f := range open {
		if f.Plugin.RequiredVersion == "" {
			needsUpdate[matchOf(f)] = true
		}
	}
	for _, group := range GroupUpdates(open, regularUpdate) {
		result.Updates = append(result.Updates, toUpdate(group, needsUpdate))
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

// match is an advisory in an environment, in whichever packages.
type match struct {
	environmentID int32
	advisoryID    string
}

func matchOf(f Finding) match {
	return match{f.Row.EnvironmentID, f.Row.AdvisoryID}
}

// protections lists what the security plugin fixes, together with the shops
// where it does. Advisories with the same shops are one entry. The plugin only
// fixes Shopware itself, so an advisory that is still open in a library of the
// shop is not listed.
func protections(open, covered []Finding) []api.AdvisoryProtection {
	stillOpen := make(map[match]bool)
	for _, f := range open {
		stillOpen[matchOf(f)] = true
	}
	covered = slices.DeleteFunc(covered, func(f Finding) bool { return stillOpen[matchOf(f)] })

	environments := make(map[string]string)
	for _, group := range GroupBy(covered, func(f Finding) string { return f.Row.AdvisoryID }) {
		var ids []int32
		for _, f := range group {
			ids = append(ids, f.Row.EnvironmentID)
		}
		slices.Sort(ids)
		environments[group[0].Row.AdvisoryID] = fmt.Sprint(slices.Compact(ids))
	}
	out := []api.AdvisoryProtection{}
	for _, group := range GroupBy(covered, func(f Finding) string { return environments[f.Row.AdvisoryID] }) {
		out = append(out, api.AdvisoryProtection{Advisories: closedAdvisories(group), Shops: updateShops(group)})
	}
	slices.SortStableFunc(out, func(a, b api.AdvisoryProtection) int {
		return cmp.Or(cmp.Compare(len(b.Shops), len(a.Shops)), cmp.Compare(len(b.Advisories), len(a.Advisories)))
	})
	return out
}

func toUpdate(group []Finding, needsUpdate map[match]bool) api.AdvisoryUpdate {
	u := regularUpdate(group[0])
	out := api.AdvisoryUpdate{
		Subject:    u.Subject,
		Line:       u.Line,
		Urgent:     slices.ContainsFunc(group, func(f Finding) bool { return f.Urgent }),
		Packages:   []string{},
		Advisories: closedAdvisories(group),
		Shops:      updateShops(group),
	}
	target, needsShopware := Target(u, group)
	if target != "" {
		out.TargetVersion = &target
	}
	out.NeedsShopware = needsShopware
	if u.Subject != shopwareSubject && !isRuntime(u.Subject) {
		for _, f := range group {
			out.Packages = append(out.Packages, f.Row.PackageName)
		}
		slices.Sort(out.Packages)
		out.Packages = slices.Compact(out.Packages)
	}
	if u.Subject == shopwareSubject {
		out.Plugin = pluginAlternative(group, needsUpdate)
	}
	return out
}

// pluginAlternative is the security plugin version that fixes advisories of a
// Shopware update too, for who can't update yet. It counts an advisory only if
// the plugin closes it in every shop that the update is for: needsUpdate holds
// where it can't, also because of another package.
func pluginAlternative(group []Finding, needsUpdate map[match]bool) *api.AdvisoryPluginAlternative {
	var out api.AdvisoryPluginAlternative
	for _, findings := range GroupBy(group, func(f Finding) string { return f.Row.AdvisoryID }) {
		if slices.ContainsFunc(findings, func(f Finding) bool { return needsUpdate[matchOf(f)] }) {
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
