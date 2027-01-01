package account

import (
	"encoding/json"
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
	dependency.PackageName = "twig/twig"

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
		dependency,
	})
	require.NoError(t, err)

	type summary struct {
		kind, subject, target, urgency string
		environments                   []int
		advisories                     []string
	}
	var got []summary
	for _, task := range tasks {
		item := summary{kind: task.Kind, subject: task.Subject, urgency: task.Urgency, environments: task.EnvironmentIds}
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
		{taskPackageUpdate, "twig/twig", "", urgencySoon, []int{3}, []string{"F"}},
	}, got)
}

func TestCheckUrgency(t *testing.T) {
	assert.Equal(t, urgencyToday, checkUrgency("frosh.cacheWarning", true))
	assert.Equal(t, urgencyToday, checkUrgency("https.certificate_expiry", false))
	assert.Equal(t, urgencySoon, checkUrgency("admin.worker", false))
	assert.Equal(t, urgencySoon, checkUrgency("frosh.phpOutdated", false))
	assert.Equal(t, urgencyLater, checkUrgency("frosh.cacheWarning", false))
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
