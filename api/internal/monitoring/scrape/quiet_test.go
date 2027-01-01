package scrape

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/shopware/checker"
)

func TestQuietAdvisoryChange(t *testing.T) {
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
			assert.Equal(t, tt.quiet, quietAdvisoryChange(oldChecks, newChecks, tt.ignores, tt.degraded))
		})
	}
}
