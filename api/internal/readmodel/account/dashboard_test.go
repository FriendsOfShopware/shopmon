package account

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
)

func advisoryRow(environmentID int32, id, severity, shopware, patched string) queries.ListDashboardAdvisoriesRow {
	return queries.ListDashboardAdvisoriesRow{
		EnvironmentID: environmentID, AdvisoryID: id, Severity: severity, ShopwareVersion: shopware,
		MessageKey: "check.security.advisoryCve", FirstPatchedVersions: json.RawMessage(patched),
	}
}

func TestUpdateTasksMergeAdvisoriesIntoUpdates(t *testing.T) {
	const patched = `{"6.6":"6.6.10.18","6.7":"6.7.9.0"}`
	plugin := advisoryRow(1, "D", "medium", "6.7.8.0", `{}`)
	plugin.MessageKey, plugin.PluginFixVersion = "check.security.advisoryPluginOutdatedShopmon", "4.0.9"
	pluginNewer := plugin
	pluginNewer.EnvironmentID, pluginNewer.AdvisoryID, pluginNewer.PluginFixVersion = 2, "E", "4.0.10"
	olderBranch := plugin
	olderBranch.ShopwareVersion = "6.6.1.0"
	olderBranch.EnvironmentID, olderBranch.PluginFixVersion = 3, "3.0.2"
	dependency := advisoryRow(3, "F", "low", "6.6.1.0", `{}`)
	dependency.PackageName, dependency.InstalledVersion, dependency.AffectedVersions = "twig/twig", "v3.1.0", ">=3.0.0,<3.14.0"
	dependencyNewer := dependency
	dependencyNewer.AdvisoryID, dependencyNewer.AffectedVersions = "H", "<2.9.0|>=3.0.0,<3.20.1"
	otherMajor := dependency
	otherMajor.InstalledVersion, otherMajor.AffectedVersions = "2.8.0", "<2.9.0|>=3.0.0,<3.20.1"
	noFix := otherMajor
	noFix.AdvisoryID, noFix.AffectedVersions = "I", ">=2.0.0,<3.0.0|>=3.0.0"
	php := dependency
	php.PackageName, php.InstalledVersion, php.AffectedVersions = "php", "8.1.30", "<8.1.34|>=8.3.0,<8.3.29"
	newerPHP := php
	newerPHP.InstalledVersion = "8.3.20"

	tasks, err := updateTasks([]queries.ListDashboardAdvisoriesRow{
		advisoryRow(1, "A", "medium", "6.7.8.0", patched),
		advisoryRow(1, "B", "high", "6.7.8.0", `{"6.7":"6.7.10.1"}`),
		plugin,
		advisoryRow(2, "A", "medium", "6.7.7.0", patched),
		pluginNewer,
		advisoryRow(3, "A", "medium", "6.6.1.0", patched),
		advisoryRow(3, "C", "", "6.6.1.0", `{}`),
		// Still affected on the version that is said to fix it.
		advisoryRow(3, "G", "low", "6.6.10.18", patched),
		olderBranch,
		dependency, dependencyNewer, otherMajor, noFix, php, newerPHP,
	})
	require.NoError(t, err)

	type summary struct {
		kind, subject, target, urgency string
		environments                   []int
		advisories                     []string
	}
	var got []summary
	for _, task := range tasks {
		item := summary{kind: task.Kind, subject: task.Subject, urgency: task.Urgency, environments: environmentsOf(task)}
		if task.TargetVersion != nil {
			item.target = *task.TargetVersion
		}
		for _, advisory := range task.Advisories {
			item.advisories = append(item.advisories, advisory.Id)
		}
		got = append(got, item)
	}
	assert.Equal(t, []summary{
		// The highest patched version closes every advisory; worst one first.
		{taskShopwareUpdate, "6.7", "6.7.10.1", urgencyToday, []int{1, 2}, []string{"B", "A"}},
		{taskPluginUpdate, "6.7", "4.0.10", urgencySoon, []int{1, 2}, []string{"D", "E"}},
		{taskShopwareUpdate, "6.6", "6.6.10.18", urgencySoon, []int{3}, []string{"A"}},
		// Without a known fix the task must not claim that 6.6.10.18 closes it.
		{taskShopwareUpdate, "6.6", "", urgencySoon, []int{3}, []string{"G", "C"}},
		{taskPluginUpdate, "6.6", "3.0.2", urgencySoon, []int{3}, []string{"D"}},
		{taskPackageUpdate, "twig/twig", "3.20.1", urgencySoon, []int{3}, []string{"F", "H"}},
		{taskPackageUpdate, "twig/twig", "", urgencySoon, []int{3}, []string{"F", "I"}},
		{taskRuntimeUpdate, "PHP", "8.1.34", urgencySoon, []int{3}, []string{"F"}},
		{taskRuntimeUpdate, "PHP", "8.3.29", urgencySoon, []int{3}, []string{"F"}},
	}, got)
}

func environmentsOf(task api.DashboardTask) []int {
	var ids []int
	for _, detail := range task.Details {
		if !slices.Contains(ids, detail.EnvironmentId) {
			ids = append(ids, detail.EnvironmentId)
		}
	}
	return ids
}

func checkRow(environmentID int32, id, level, params string) queries.ListDashboardChecksRow {
	return queries.ListDashboardChecksRow{
		EnvironmentID: environmentID, CheckID: id, IsRed: level == "red", Message: id, MessageKey: "check." + id, Params: []byte(params),
	}
}

// The FroshTools rows are what version 3.19.1 reports.
func TestCheckTasks(t *testing.T) {
	tasks, err := checkTasks([]queries.ListDashboardChecksRow{
		checkRow(1, "frosh.PHP Version", "red", `{"snippet":"PHP Version","current":"8.1.33","recommended":"min 8.2.0"}`),
		checkRow(1, "frosh.PHP value opcache.enable_file_override", "yellow", `{"current":"0","recommended":"1"}`),
		checkRow(1, "frosh.PHP value zend.assertions", "yellow", `{"current":"1","recommended":"-1"}`),
		checkRow(1, "frosh.Admin-Worker", "yellow", `{"current":"enabled","recommended":"disabled"}`),
		checkRow(1, "admin.worker", "yellow", `null`),
		checkRow(1, "frosh.Scheduled tasks overdue", "yellow", `{"current":"90 mins","recommended":"max 10 mins"}`),
		checkRow(1, "task.1", "yellow", `{"name":"log_entry.cleanup"}`),
		checkRow(1, "frosh.Brand new check", "red", `{"current":"a","recommended":"b"}`),
		checkRow(2, "frosh.PHP Version", "red", `{"current":"8.0.30","recommended":"min 8.2.0"}`),
		checkRow(2, "frosh.Memory-Limit", "red", `{"current":"128 MB","recommended":"min 512 MB"}`),
		checkRow(2, "frosh.Brand new check", "red", `{"current":"c","recommended":"b"}`),
		checkRow(2, "custom", "red", `{}`),
	})
	require.NoError(t, err)

	type summary struct {
		kind, action, urgency string
		details               []api.DashboardTaskDetail
	}
	got := make([]summary, len(tasks))
	for i, task := range tasks {
		got[i] = summary{task.Kind, task.Action, task.Urgency, task.Details}
	}
	assert.Equal(t, []summary{
		{"check", "phpVersion", urgencySoon, []api.DashboardTaskDetail{{EnvironmentId: 1, Current: "8.1.33", Recommended: "min 8.2.0"}, {EnvironmentId: 2, Current: "8.0.30", Recommended: "min 8.2.0"}}},
		// One row for all PHP settings, as urgent as the worst of them.
		{"check", "phpSettings", urgencySoon, []api.DashboardTaskDetail{
			{EnvironmentId: 1, Name: "opcache.enable_file_override", Current: "0", Recommended: "1"}, {EnvironmentId: 1, Name: "zend.assertions", Current: "1", Recommended: "-1"}, {EnvironmentId: 2, Name: "memory_limit", Current: "128 MB", Recommended: "min 512 MB"},
		}},
		// FroshTools and Shopmon report the same thing.
		{"check", "adminWorker", urgencySoon, []api.DashboardTaskDetail{{EnvironmentId: 1, Current: "enabled", Recommended: "disabled"}}},
		{"tasks", "", urgencySoon, []api.DashboardTaskDetail{{EnvironmentId: 1, Name: "log_entry.cleanup"}}},
		{"check", "", urgencySoon, []api.DashboardTaskDetail{{EnvironmentId: 1, Current: "a", Recommended: "b"}, {EnvironmentId: 2, Current: "c", Recommended: "b"}}},
		{"check", "", urgencyToday, []api.DashboardTaskDetail{{EnvironmentId: 2}}},
	}, got)
}

func TestCompareTasks(t *testing.T) {
	outage := newTask(taskOutage, urgencyToday)
	critical, high := newTask(taskShopwareUpdate, urgencyToday), newTask(taskShopwareUpdate, urgencyToday)
	critical.Advisories = []api.DashboardAdvisory{{Severity: "critical"}}
	high.Advisories = []api.DashboardAdvisory{{Severity: "high"}}
	assert.Negative(t, compareTasks(outage, critical))
	assert.Negative(t, compareTasks(critical, high))
	assert.Negative(t, compareTasks(newTask("check", urgencyToday), newTask(taskShopwareUpdate, urgencySoon)))
}
