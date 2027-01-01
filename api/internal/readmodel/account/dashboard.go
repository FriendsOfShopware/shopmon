package account

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/version"
)

const (
	urgencyToday = "today"
	urgencySoon  = "soon"
	urgencyLater = "later"

	taskOutage           = "outage"
	taskConnection       = "connection"
	taskShopwareUpdate   = "shopwareUpdate"
	taskPluginInstall    = "securityPluginInstall"
	taskPluginUpdate     = "securityPluginUpdate"
	taskPackageUpdate    = "packageUpdate"
	taskRuntimeUpdate    = "runtimeUpdate"
	taskExtensionUpdates = "extensionUpdates"
)

// Order of the urgencies, and of the kinds within one. Kinds not listed follow.
var (
	urgencyOrder = []string{urgencyToday, urgencySoon, urgencyLater}
	kindOrder    = []string{taskOutage, taskConnection, taskShopwareUpdate, taskPluginUpdate, taskPluginInstall, taskPackageUpdate}
	severities   = []string{"critical", "high", "medium", "low", "none"}
)

// Dashboard lists what needs doing in the active organization's shops. A
// dashboardID limits it to the shops of that saved dashboard.
func (s *Service) Dashboard(ctx context.Context, userID string, activeOrgID, dashboardID *string) (api.AccountDashboard, error) {
	result := api.AccountDashboard{Tasks: []api.DashboardTask{}}
	if activeOrgID == nil {
		return result, nil
	}
	orgID := *activeOrgID

	outages, err := s.queries.ListDashboardOutages(ctx, queries.ListDashboardOutagesParams{
		UserID: userID, OrganizationID: orgID, DashboardID: dashboardID,
	})
	if err != nil {
		return result, fmt.Errorf("list dashboard outages: %w", err)
	}
	advisories, err := s.queries.ListDashboardAdvisories(ctx, queries.ListDashboardAdvisoriesParams{
		UserID: userID, OrganizationID: orgID, DashboardID: dashboardID,
	})
	if err != nil {
		return result, fmt.Errorf("list dashboard advisories: %w", err)
	}
	checks, err := s.queries.ListDashboardChecks(ctx, queries.ListDashboardChecksParams{
		UserID: userID, OrganizationID: orgID, DashboardID: dashboardID,
	})
	if err != nil {
		return result, fmt.Errorf("list dashboard checks: %w", err)
	}
	extensions, err := s.queries.ListDashboardExtensionVersions(ctx, queries.ListDashboardExtensionVersionsParams{
		UserID: userID, OrganizationID: orgID, DashboardID: dashboardID,
	})
	if err != nil {
		return result, fmt.Errorf("list dashboard extension versions: %w", err)
	}

	result.Tasks = append(result.Tasks, outageTasks(outages)...)
	updates, err := updateTasks(advisories)
	if err != nil {
		return result, err
	}
	result.Tasks = append(result.Tasks, updates...)
	actions, err := checkTasks(checks)
	if err != nil {
		return result, err
	}
	result.Tasks = append(result.Tasks, actions...)
	if task := extensionTask(extensions); len(task.Details) > 0 {
		result.Tasks = append(result.Tasks, task)
	}
	slices.SortStableFunc(result.Tasks, compareTasks)
	return result, nil
}

func newTask(kind, urgency string) api.DashboardTask {
	return api.DashboardTask{
		Kind: kind, Urgency: urgency,
		Advisories: []api.DashboardAdvisory{}, Details: []api.DashboardTaskDetail{}, Params: map[string]any{},
	}
}

func compareTasks(a, b api.DashboardTask) int {
	return cmp.Or(
		cmp.Compare(rank(urgencyOrder, a.Urgency), rank(urgencyOrder, b.Urgency)),
		cmp.Compare(rank(kindOrder, a.Kind), rank(kindOrder, b.Kind)),
		cmp.Compare(worstSeverity(a.Advisories), worstSeverity(b.Advisories)),
		cmp.Compare(shopCount(b), shopCount(a)),
		cmp.Compare(a.Subject+a.Action, b.Subject+b.Action),
	)
}

func shopCount(task api.DashboardTask) int {
	shops := make(map[int]struct{})
	for _, detail := range task.Details {
		shops[detail.EnvironmentId] = struct{}{}
	}
	return len(shops)
}

// rank is the position of value in order, after the end for an unknown one.
func rank(order []string, value string) int {
	if i := slices.Index(order, value); i >= 0 {
		return i
	}
	return len(order)
}

func worstSeverity(advisories []api.DashboardAdvisory) int {
	worst := len(severities)
	for _, advisory := range advisories {
		worst = min(worst, rank(severities, advisory.Severity))
	}
	return worst
}

func outageTasks(rows []queries.ListDashboardOutagesRow) []api.DashboardTask {
	down := newTask(taskOutage, urgencyToday)
	// Shopmon cannot see new problems in these shops.
	unread := newTask(taskConnection, urgencyToday)
	for _, row := range rows {
		if !row.IsDown {
			addDetail(&unread, api.DashboardTaskDetail{EnvironmentId: int(row.EnvironmentID)})
			continue
		}
		addDetail(&down, api.DashboardTaskDetail{EnvironmentId: int(row.EnvironmentID)})
		if row.StartedAt.Valid && (down.Since == nil || row.StartedAt.Time.Before(*down.Since)) {
			since := row.StartedAt.Time
			down.Since = &since
		}
	}
	return slices.DeleteFunc([]api.DashboardTask{down, unread}, func(task api.DashboardTask) bool {
		return len(task.Details) == 0
	})
}

// updateTasks turns advisories into the updates that resolve them, so ten
// advisories closed by one Shopware release are one task. Shops on different
// release lines need different versions and stay apart.
func updateTasks(rows []queries.ListDashboardAdvisoriesRow) ([]api.DashboardTask, error) {
	type key struct {
		kind, subject, line string
		known               bool
	}
	groups := make(map[key]*api.DashboardTask)
	packages := make(map[key]packageVersions)
	var order []key
	for _, row := range rows {
		k := key{}
		target, installed := "", row.ShopwareVersion
		switch {
		case row.PackageName != "":
			k.kind, k.subject = taskPackageUpdate, row.PackageName
			// Shops on another major version need another release.
			installed = row.InstalledVersion
			k.line, _, _ = strings.Cut(strings.TrimPrefix(installed, "v"), ".")
			// Advisories also cover what the server runs, which Composer can't update.
			if name := runtimes[row.PackageName]; name != "" {
				k.kind, k.subject, k.line = taskRuntimeUpdate, name, releaseLine(installed)
			}
		case strings.Contains(row.MessageKey, "advisoryPluginOutdated"), strings.Contains(row.MessageKey, "advisoryInstallPlugin"):
			k.kind = taskPluginInstall
			if strings.Contains(row.MessageKey, "advisoryPluginOutdated") {
				k.kind = taskPluginUpdate
			}
			target, installed = row.PluginFixVersion, row.PluginVersion
			// Each line has its own plugin branch, whose fixes the others lack.
			k.subject = releaseLine(row.ShopwareVersion)
		default:
			k.kind, k.subject = taskShopwareUpdate, releaseLine(row.ShopwareVersion)
			var patched map[string]string
			if err := json.Unmarshal(row.FirstPatchedVersions, &patched); err != nil {
				return nil, fmt.Errorf("decode patched versions of %s: %w", row.AdvisoryID, err)
			}
			target = patched[k.subject]
			// Affected although it has that version: it is not the fix.
			if target != "" && version.Compare(row.ShopwareVersion, target) >= 0 {
				target = ""
			}
		}
		// A package has one row, which names a version only if that closes all
		// of its advisories in every shop.
		if row.PackageName != "" {
			versions := packages[k]
			versions.affected = append(versions.affected, row.AffectedVersions)
			if versions.installed == "" || version.Compare(installed, versions.installed) > 0 {
				versions.installed = installed
			}
			packages[k] = versions
		}
		k.known = target != ""

		task, ok := groups[k]
		if !ok {
			created := newTask(k.kind, urgencySoon)
			created.Subject = k.subject
			task = &created
			groups[k] = task
			order = append(order, k)
		}
		if target != "" && (task.TargetVersion == nil || version.Compare(target, *task.TargetVersion) > 0) {
			task.TargetVersion = &target
		}
		addDetail(task, api.DashboardTaskDetail{EnvironmentId: int(row.EnvironmentID), Current: installed})
		if !slices.ContainsFunc(task.Advisories, func(a api.DashboardAdvisory) bool { return a.Id == row.AdvisoryID }) {
			task.Advisories = append(task.Advisories, api.DashboardAdvisory{Id: row.AdvisoryID, Title: row.Title, Severity: row.Severity})
		}
		if row.Severity == "critical" || row.Severity == "high" {
			task.Urgency = urgencyToday
		}
	}

	tasks := make([]api.DashboardTask, 0, len(order))
	for _, k := range order {
		task := groups[k]
		if versions, ok := packages[k]; ok {
			// Same lines as the group: 8.3 for PHP, 4 for a library.
			lineParts := strings.Count(k.line, ".") + 1
			if target := version.FirstFixed(versions.installed, versions.affected, lineParts); target != "" {
				task.TargetVersion = &target
			}
		}
		slices.SortStableFunc(task.Advisories, func(a, b api.DashboardAdvisory) int {
			return cmp.Compare(rank(severities, a.Severity), rank(severities, b.Severity))
		})
		tasks = append(tasks, *task)
	}
	return tasks, nil
}

// runtimes are the advisory packages that are not Composer packages.
var runtimes = map[string]string{"php": "PHP", "mysql": "MySQL", "mariadb": "MariaDB"}

// packageVersions holds the newest installed version and the ranges to leave.
type packageVersions struct {
	installed string
	affected  []string
}

// releaseLine returns the release line of a version: "6.7" for "6.7.8.0".
func releaseLine(shopwareVersion string) string {
	parts := strings.SplitN(shopwareVersion, ".", 3)
	if len(parts) < 2 {
		return shopwareVersion
	}
	return parts[0] + "." + parts[1]
}

func extensionTask(rows []queries.ListDashboardExtensionVersionsRow) api.DashboardTask {
	task := newTask(taskExtensionUpdates, urgencyLater)
	for _, row := range rows {
		if version.IsNewer(row.Version, row.LatestVersion) {
			addDetail(&task, api.DashboardTaskDetail{
				EnvironmentId: int(row.EnvironmentID), Name: row.Name, Current: row.Version, Recommended: row.LatestVersion,
			})
		}
	}
	return task
}
