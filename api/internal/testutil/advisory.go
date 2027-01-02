package testutil

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// NotifiedAdvisories returns the advisories an environment's people were told
// about. One that was told in several ways is listed once.
func (e *TestEnv) NotifiedAdvisories(t *testing.T, environmentID int32) []string {
	t.Helper()
	rows, err := e.Pool.Query(context.Background(),
		`SELECT DISTINCT advisory_id FROM environment_advisory_notified WHERE environment_id = $1 ORDER BY advisory_id`, environmentID)
	require.NoError(t, err)
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	require.NoError(t, rows.Err())
	return ids
}
