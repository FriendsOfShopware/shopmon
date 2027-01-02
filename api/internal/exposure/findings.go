// Package exposure works out which advisories are open in which shops, and
// which updates close them. The alerts and the advisories page share it.
package exposure

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/checker"
	"github.com/friendsofshopware/shopmon/api/internal/version"
)

// Finding is an open advisory in one package of one environment.
type Finding struct {
	Row queries.ListOpenEnvironmentAdvisoriesRow
	// Severity is the rating people see: an admin's, else the published one.
	Severity string
	Urgent   bool
	Plugin   checker.PluginResolution
}

// Load returns the open advisories, and apart from them the ones that the
// installed security plugin already fixes. It leaves out what a shop ignores.
func Load(ctx context.Context, q *queries.Queries, params queries.ListOpenEnvironmentAdvisoriesParams) (open, covered []Finding, err error) {
	rows, err := q.ListOpenEnvironmentAdvisories(ctx, params)
	if err != nil {
		return nil, nil, fmt.Errorf("list open advisories: %w", err)
	}
	// Without the plugin's fixes every advisory would look open. A late alert
	// is better than a wrong one, and the next pass is an hour away.
	fixes, err := loadPluginFixes(ctx, q)
	if err != nil {
		return nil, nil, err
	}

	ignores := make(map[int32][]string)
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

		f := Finding{Row: row, Severity: deref(row.Severity)}
		if override := strings.TrimSpace(deref(row.SeverityOverride)); override != "" {
			f.Severity = override
		}
		f.Severity = strings.ToLower(strings.TrimSpace(f.Severity))
		f.Plugin = fixes.Resolve(deref(row.GhsaID), row.PackageName, row.ShopwareVersion, &checker.Extension{
			Name: "SwagPlatformSecurity", Version: row.PluginVersion, Active: row.PluginActive, Installed: row.PluginActive,
		})
		if f.Plugin.State == checker.CoverageCovered {
			covered = append(covered, f)
			continue
		}
		f.Urgent = checker.IsUrgentAdvisory(f.Severity, row.PackageName)
		open = append(open, f)
	}

	// An advisory is told as a whole: where it is urgent for Shopware, the
	// library it also affects in that shop belongs into the same alert.
	type told struct {
		environmentID int32
		advisoryID    string
	}
	key := func(f Finding) told { return told{f.Row.EnvironmentID, f.Row.AdvisoryID} }
	urgent := make(map[told]bool)
	for _, f := range open {
		if f.Urgent {
			urgent[key(f)] = true
		}
	}
	for i := range open {
		open[i].Urgent = urgent[key(open[i])]
	}
	return open, covered, nil
}

func loadPluginFixes(ctx context.Context, q *queries.Queries) (checker.PluginFixes, error) {
	rows, err := q.ListSecurityPluginFixes(ctx)
	if err != nil {
		return checker.PluginFixes{}, fmt.Errorf("list security plugin fixes: %w", err)
	}
	branches, err := q.ListSecurityPluginCoverage(ctx)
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

// GroupUpdates groups findings by the update that closes them, the worst and
// largest first. Other release lines need another version and stay apart.
func GroupUpdates(findings []Finding, updateOf func(Finding) Update) [][]Finding {
	groups := GroupBy(findings, func(f Finding) string {
		u := updateOf(f)
		return u.Subject + " " + u.Line
	})
	slices.SortStableFunc(groups, func(a, b []Finding) int {
		return cmp.Or(CompareSeverity(WorstSeverity(a), WorstSeverity(b)), cmp.Compare(len(b), len(a)), cmp.Compare(a[0].Row.PackageName, b[0].Row.PackageName))
	})
	return groups
}

// WorstSeverity is the highest severity of the findings.
func WorstSeverity(findings []Finding) string {
	return slices.MinFunc(findings, func(a, b Finding) int { return CompareSeverity(a.Severity, b.Severity) }).Severity
}

const (
	shopwareSubject = "Shopware"
	pluginSubject   = "SwagPlatformSecurity"
	symfonySubject  = "Symfony"
)

// Update is what has to be updated, and the release line it is on.
type Update struct {
	Subject, Line string
}

// SmallestUpdate names the smallest step that closes the finding: the security
// plugin where it has the fix.
func SmallestUpdate(f Finding) Update {
	if required := f.Plugin.RequiredVersion; required != "" {
		branch, _, _ := strings.Cut(required, ".")
		return Update{pluginSubject, branch}
	}
	return regularUpdate(f)
}

// regularUpdate names what has the flaw.
func regularUpdate(f Finding) Update {
	pkg := f.Row.PackageName
	minor := version.ReleaseLine(f.Row.InstalledVersion, 2)
	switch {
	case checker.IsShopwarePackage(pkg):
		return Update{shopwareSubject, minor}
	case isRuntime(pkg):
		return Update{pkg, minor}
	// The packages of the framework are released and updated together. The
	// polyfills, contracts and others in this namespace have low versions.
	// Shopware pins the minor version, so shops on another one stay apart.
	case strings.HasPrefix(pkg, "symfony/") && version.Compare(f.Row.InstalledVersion, "5") >= 0:
		return Update{symfonySubject, minor}
	default:
		return Update{pkg, version.ReleaseLine(f.Row.InstalledVersion, 1)}
	}
}

// isRuntime reports whether Composer can't update the package.
func isRuntime(packageName string) bool {
	return packageName == "php" || packageName == "mysql" || packageName == "mariadb"
}

// Target is the version that closes all findings of a group, or empty when that
// is not known for each of them.
func Target(u Update, group []Finding) string {
	subject, line := u.Subject, u.Line
	if subject == pluginSubject || subject == shopwareSubject {
		target := ""
		for _, f := range group {
			fix := f.Plugin.RequiredVersion
			if subject == shopwareSubject {
				fix = shopwareFix(f, line)
			}
			if fix == "" {
				return ""
			}
			if target == "" || version.Compare(fix, target) > 0 {
				target = fix
			}
		}
		// GitHub's version is the lowest of all Shopware packages, and a later
		// advisory can affect it again. A shop can also be newer than it.
		if subject == shopwareSubject && slices.ContainsFunc(group, func(f Finding) bool {
			affected, err := version.Satisfies(target, f.Row.AffectedVersions)
			return affected || err != nil || !version.IsNewer(f.Row.InstalledVersion, target)
		}) {
			return ""
		}
		return target
	}
	installed, affected := "", make([]string, 0, len(group))
	for _, f := range group {
		affected = append(affected, f.Row.AffectedVersions)
		if installed == "" || version.Compare(f.Row.InstalledVersion, installed) > 0 {
			installed = f.Row.InstalledVersion
		}
	}
	// Every shop repeats the same few ranges, and checking them is slow.
	slices.Sort(affected)
	affected = slices.Compact(affected)
	target := version.FirstFixed(installed, affected, strings.Count(line, ".")+1)
	// Another minor version of Symfony only comes with a Shopware update.
	if subject == symfonySubject && target != "" && version.ReleaseLine(target, 2) != line {
		return ""
	}
	return target
}

// shopwareFix is GitHub's fixed version for the release line, else what an
// admin recommends. Each only counts if it is on the line, newer than the
// installed version and not affected itself.
func shopwareFix(f Finding, line string) string {
	for _, fix := range []string{
		patchedVersion(f.Row.FirstPatchedVersions, line),
		strings.TrimPrefix(strings.TrimSpace(deref(f.Row.RecommendedUpgrade)), "v"),
	} {
		if version.ReleaseLine(fix, 2) != line || !version.IsNewer(f.Row.InstalledVersion, fix) {
			continue
		}
		if affected, err := version.Satisfies(fix, f.Row.AffectedVersions); err == nil && !affected {
			return fix
		}
	}
	return ""
}

// GroupBy collects findings with the same key, in order of appearance.
func GroupBy(findings []Finding, key func(Finding) string) [][]Finding {
	index := make(map[string]int)
	var groups [][]Finding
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

// CompareSeverity sorts the worst first and unrated last.
func CompareSeverity(a, b string) int {
	order := []string{"critical", "high", "medium", "low", "none"}
	rank := func(severity string) int {
		if i := slices.Index(order, severity); i >= 0 {
			return i
		}
		return len(order)
	}
	return cmp.Compare(rank(a), rank(b))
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

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
