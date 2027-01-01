package scrape

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/checker"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
)

func TestRoutineAdvisoryChange(t *testing.T) {
	type levels map[string]string
	tests := []struct {
		name     string
		old, new levels
		ignores  []string
		degraded bool
		quiet    bool
	}{
		{"routine advisory appears", levels{}, levels{"security.A": "yellow"}, nil, true, true},
		{"urgent advisory appears", levels{}, levels{"security.A": "red"}, nil, true, false},
		{"another check fails too", levels{}, levels{"security.A": "yellow", "task.x": "yellow"}, nil, true, false},
		{"that other check is ignored", levels{}, levels{"security.A": "yellow", "task.x": "yellow"}, []string{"task.x"}, true, true},
		{"routine advisory is fixed", levels{"security.A": "yellow"}, levels{}, nil, false, true},
		{"advisory is rated lower", levels{"security.A": "red"}, levels{"security.A": "yellow"}, nil, false, true},
		{"urgent advisory is fixed", levels{"security.A": "red"}, levels{}, nil, false, false},
		{"another check recovers", levels{"task.x": "yellow"}, levels{"task.x": "green"}, nil, false, false},
		{"nothing explains it", levels{}, levels{}, nil, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var oldChecks []queries.EnvironmentCheck
			for id, level := range tt.old {
				oldChecks = append(oldChecks, queries.EnvironmentCheck{CheckID: id, Level: level})
			}
			var newChecks []checker.Check
			for id, level := range tt.new {
				newChecks = append(newChecks, checker.Check{ID: id, Level: checker.Status(level)})
			}
			assert.Equal(t, tt.quiet, routineAdvisoryChange(oldChecks, newChecks, tt.ignores, tt.degraded).only)
		})
	}
}

// A change may only stay quiet when the weekly summary has the advisory. The
// checks also find ones that the stored matches don't have.
func TestSilenceRoutineAdvisoriesNeedsTheSummary(t *testing.T) {
	env := testutil.SetupDB(t)
	ctx := context.Background()
	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Org One", "org-one", "user-1")
	id := int32(env.SeedEnvironment(t, "org-1", env.SeedShop(t, "org-1", "Alpha"), "Production", "https://example.com"))
	for _, advisory := range []string{"CVE-1", "CVE-2"} {
		_, err := env.Pool.Exec(ctx, `INSERT INTO composer_advisory (advisory_id, title, cve) VALUES ($1, $1, $1)`, advisory)
		require.NoError(t, err)
	}
	require.NoError(t, env.Queries.UpsertEnvironmentAdvisoryMatch(ctx, queries.UpsertEnvironmentAdvisoryMatchParams{
		EnvironmentID: id, AdvisoryID: "CVE-1", PackageName: "php", InstalledVersion: "8.3.1", AffectedVersions: "<8.3.2",
	}))

	silent := func(before, after []string, level string, degraded bool) bool {
		res := &scrapeResult{transition: &statusTransition{degraded: degraded}, decision: &statusDecision{}}
		for _, c := range before {
			res.decision.oldChecks = append(res.decision.oldChecks, queries.EnvironmentCheck{CheckID: c, Level: level})
		}
		for _, c := range after {
			res.checks = append(res.checks, checker.Check{ID: c, Level: checker.StatusYellow})
		}
		require.NoError(t, silenceRoutineAdvisories(ctx, env.Queries, id, res))
		return res.transition.silent
	}
	both := []string{"security.CVE-1", "security.CVE-2"}
	assert.True(t, silent(nil, both[:1], "", true))
	assert.False(t, silent(nil, both, "", true), "the summary does not have CVE-2")
	assert.True(t, silent(both, both, "red", false), "rated lower, not fixed")
	assert.False(t, silent(both, nil, "yellow", false), "the status message announced them")

	require.NoError(t, env.Queries.UpsertEnvironmentSbomState(ctx, queries.UpsertEnvironmentSbomStateParams{EnvironmentID: id, Supported: true, ComponentCount: 1}))
	assert.True(t, silent(both, nil, "yellow", false))
}
