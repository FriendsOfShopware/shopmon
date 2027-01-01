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
	for _, row := range checks {
		task, err := checkTask(row)
		if err != nil {
			return result, err
		}
		result.Tasks = append(result.Tasks, task)
	}
	if task := extensionTask(extensions); len(task.Extensions) > 0 {
		result.Tasks = append(result.Tasks, task)
	}
	slices.SortStableFunc(result.Tasks, compareTasks)
	return result, nil
}

func newTask(kind, urgency string) api.DashboardTask {
	return api.DashboardTask{
		Kind: kind, Urgency: urgency,
		Advisories: []api.DashboardAdvisory{}, EnvironmentIds: []int{}, Extensions: []string{}, Params: map[string]any{},
	}
}

func compareTasks(a, b api.DashboardTask) int {
	return cmp.Or(
		cmp.Compare(rank(urgencyOrder, a.Urgency), rank(urgencyOrder, b.Urgency)),
		cmp.Compare(rank(kindOrder, a.Kind), rank(kindOrder, b.Kind)),
		cmp.Compare(worstSeverity(a.Advisories), worstSeverity(b.Advisories)),
		cmp.Compare(len(b.EnvironmentIds), len(a.EnvironmentIds)),
		cmp.Compare(a.Subject, b.Subject),
	)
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
			unread.EnvironmentIds = append(unread.EnvironmentIds, int(row.EnvironmentID))
			continue
		}
		down.EnvironmentIds = append(down.EnvironmentIds, int(row.EnvironmentID))
		if row.StartedAt.Valid && (down.Since == nil || row.StartedAt.Time.Before(*down.Since)) {
			since := row.StartedAt.Time
			down.Since = &since
		}
	}
	return slices.DeleteFunc([]api.DashboardTask{down, unread}, func(task api.DashboardTask) bool {
		return len(task.EnvironmentIds) == 0
	})
}

// updateTasks turns advisories into the updates that resolve them, so ten
// advisories closed by one Shopware release are one task. Shops on different
// release lines need different versions and stay apart.
func updateTasks(rows []queries.ListDashboardAdvisoriesRow) ([]api.DashboardTask, error) {
	type key struct {
		kind, subject string
		known         bool
	}
	groups := make(map[key]*api.DashboardTask)
	var order []key
	for _, row := range rows {
		k := key{}
		target := ""
		switch {
		case row.PackageName != "":
			k.kind, k.subject = taskPackageUpdate, row.PackageName
		case strings.Contains(row.MessageKey, "advisoryPluginOutdated"), strings.Contains(row.MessageKey, "advisoryInstallPlugin"):
			k.kind = taskPluginInstall
			if strings.Contains(row.MessageKey, "advisoryPluginOutdated") {
				k.kind = taskPluginUpdate
			}
			target = row.PluginFixVersion
			// Each line has its own plugin branch, whose fixes the others lack.
			k.subject = shopwareLine(row.ShopwareVersion)
		default:
			k.kind, k.subject = taskShopwareUpdate, shopwareLine(row.ShopwareVersion)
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
		k.known = target != ""

		task, ok := groups[k]
		if !ok {
			created := newTask(k.kind, urgencySoon)
			created.Subject = k.subject
			task = &created
			groups[k] = task
			order = append(order, k)
		}
		if k.known && (task.TargetVersion == nil || version.Compare(target, *task.TargetVersion) > 0) {
			task.TargetVersion = &target
		}
		// Rows arrive ordered by environment.
		if id := int(row.EnvironmentID); len(task.EnvironmentIds) == 0 || task.EnvironmentIds[len(task.EnvironmentIds)-1] != id {
			task.EnvironmentIds = append(task.EnvironmentIds, id)
		}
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
		slices.SortStableFunc(task.Advisories, func(a, b api.DashboardAdvisory) int {
			return cmp.Compare(rank(severities, a.Severity), rank(severities, b.Severity))
		})
		tasks = append(tasks, *task)
	}
	return tasks, nil
}

// shopwareLine returns the release line of a version: "6.7" for "6.7.8.0".
func shopwareLine(shopwareVersion string) string {
	parts := strings.SplitN(shopwareVersion, ".", 3)
	if len(parts) < 2 {
		return shopwareVersion
	}
	return parts[0] + "." + parts[1]
}

func checkTask(row queries.ListDashboardChecksRow) (api.DashboardTask, error) {
	task := newTask(row.Kind, checkUrgency(row.CheckID, row.IsRed))
	task.CheckId = row.CheckID
	task.Message = row.Message
	for _, id := range row.EnvironmentIds {
		task.EnvironmentIds = append(task.EnvironmentIds, int(id))
	}
	if row.MessageKey != "" {
		task.MessageKey = &row.MessageKey
	}
	if err := json.Unmarshal(row.Params, &task.Params); err != nil {
		return task, fmt.Errorf("decode check %s params: %w", row.CheckID, err)
	}
	return task, nil
}

func checkUrgency(checkID string, isRed bool) string {
	switch {
	case isRed, checkID == "https.certificate_expiry":
		return urgencyToday
	case checkID == "frosh.phpOutdated", checkID == "frosh.mysqlOutdated", checkID == "frosh.mailerWarning":
		return urgencySoon
	case strings.HasPrefix(checkID, "frosh."), strings.HasPrefix(checkID, "aibots."), checkID == "https.post_quantum":
		// Tuning advice: nothing is broken or about to break.
		return urgencyLater
	default:
		return urgencySoon
	}
}

// extensionTask expects the rows ordered by environment.
func extensionTask(rows []queries.ListDashboardExtensionVersionsRow) api.DashboardTask {
	task := newTask(taskExtensionUpdates, urgencyLater)
	for _, row := range rows {
		if !version.IsNewer(row.Version, row.LatestVersion) {
			continue
		}
		task.Extensions = append(task.Extensions, row.Name)
		task.EnvironmentIds = append(task.EnvironmentIds, int(row.EnvironmentID))
	}
	slices.Sort(task.Extensions)
	task.Extensions = slices.Compact(task.Extensions)
	task.EnvironmentIds = slices.Compact(task.EnvironmentIds)
	return task
}
