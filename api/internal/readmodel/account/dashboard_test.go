package account

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
)

func TestBuildStatusHistory(t *testing.T) {
	now := time.Date(2026, 12, 31, 14, 0, 0, 0, time.UTC)
	at := func(month time.Month, day, hour int) pgtype.Timestamp {
		return pgtype.Timestamp{Time: time.Date(2026, month, day, hour, 0, 0, 0, time.UTC), Valid: true}
	}

	days := buildStatusHistory([]queries.ListDashboardEnvironmentsRow{
		{ID: 1, Status: "yellow", CreatedAt: at(1, 1, 0)},  // never changed
		{ID: 2, Status: "green", CreatedAt: at(1, 1, 0)},   // short outage on Dec 10
		{ID: 3, Status: "red", CreatedAt: at(1, 1, 0)},     // red since Dec 30
		{ID: 4, Status: "green", CreatedAt: at(12, 31, 9)}, // added today
	}, []queries.ListDashboardStatusEventsRow{
		{EnvironmentID: 2, OldStatus: "green", NewStatus: "red", CreatedAt: at(12, 10, 8)},
		{EnvironmentID: 2, OldStatus: "red", NewStatus: "green", CreatedAt: at(12, 10, 9)},
		{EnvironmentID: 3, OldStatus: "green", NewStatus: "red", CreatedAt: at(12, 30, 23)},
	}, now)

	require.Len(t, days, 30)
	byDate := make(map[string]api.DashboardStatusDay, len(days))
	for _, day := range days {
		byDate[day.Date] = day
	}
	assert.Equal(t, "2026-12-02", days[0].Date)
	assert.Equal(t, api.DashboardStatusDay{Date: "2026-12-02", Green: 2, Yellow: 1}, days[0])
	assert.Equal(t, api.DashboardStatusDay{Date: "2026-12-10", Green: 1, Yellow: 1, Red: 1}, byDate["2026-12-10"])
	assert.Equal(t, api.DashboardStatusDay{Date: "2026-12-11", Green: 2, Yellow: 1}, byDate["2026-12-11"])
	assert.Equal(t, api.DashboardStatusDay{Date: "2026-12-30", Green: 1, Yellow: 1, Red: 1}, byDate["2026-12-30"])
	assert.Equal(t, api.DashboardStatusDay{Date: "2026-12-31", Green: 2, Yellow: 1, Red: 1}, byDate["2026-12-31"])
}
