package environment

import (
	"testing"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)


func day(t time.Time, ok, failed int32) queries.ListUptimeDailyRow {
	return queries.ListUptimeDailyRow{Day: pgtype.Date{Time: startOfDay(t), Valid: true}, ChecksOk: ok, ChecksFailed: failed}
}

func TestUptimeHistoryCountsDowntimeFromIncidents(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	yesterday := now.AddDate(0, 0, -1)
	resolved := time.Date(2027, 1, 9, 1, 0, 0, 0, time.UTC)

	h := buildUptimeHistory(now,
		[]queries.ListUptimeDailyRow{day(yesterday, 280, 8), day(now, 140, 0)},
		nil,
		[]queries.ListUptimeIncidentsRow{{
			ID: 3, StartedAt: ts(time.Date(2027, 1, 8, 23, 0, 0, 0, time.UTC)), ResolvedAt: ts(resolved),
		}},
	)

	require.Len(t, h.Days, 90)
	assert.Equal(t, "2027-01-10", h.Days[89].Date)
	assert.Equal(t, "2027-01-08", h.Days[87].Date)

	// The incident crosses midnight: one hour on each day.
	assert.Equal(t, 3600, h.Days[87].DowntimeSeconds)
	assert.Equal(t, 3600, h.Days[88].DowntimeSeconds)
	require.NotNil(t, h.Days[87].Availability, "an incident makes a day monitored even without stored checks")
	assert.InDelta(t, 23.0/24, *h.Days[88].Availability, 1e-9)
	assert.InDelta(t, 1.0, *h.Days[89].Availability, 1e-9)
	assert.Nil(t, h.Days[0].Availability, "no data")

	// Monitored: two full days and half of today, two hours down.
	require.NotNil(t, h.Availability30d)
	assert.InDelta(t, 1-2.0/60, *h.Availability30d, 1e-9)
	assert.InDelta(t, *h.Availability30d, *h.Availability90d, 1e-9)

	require.Len(t, h.Incidents, 1)
	assert.Equal(t, 7200, h.Incidents[0].DurationSeconds)
}

func TestUptimeHistoryRunsOpenIncidentsUntilNow(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	h := buildUptimeHistory(now,
		[]queries.ListUptimeDailyRow{day(now, 100, 20)},
		nil,
		[]queries.ListUptimeIncidentsRow{{ID: 4, StartedAt: ts(now.Add(-30 * time.Minute))}},
	)
	assert.Equal(t, 1800, h.Incidents[0].DurationSeconds)
	assert.Nil(t, h.Incidents[0].ResolvedAt)
	assert.InDelta(t, 1-0.5/12, *h.Days[89].Availability, 1e-9, "today counts only the hours so far")
}

func TestUptimeHistoryWithoutChecksHasNoAvailability(t *testing.T) {
	h := buildUptimeHistory(time.Now(), nil, nil, nil)
	assert.Nil(t, h.Availability30d)
	assert.Nil(t, h.Availability90d)
	assert.Empty(t, h.Incidents)
	assert.Len(t, h.Hours, 24)
}

func TestUptimeHistoryAveragesLatencyPerHour(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 30, 0, 0, time.UTC)
	hour := time.Date(2027, 1, 10, 11, 0, 0, 0, time.UTC)
	h := buildUptimeHistory(now, nil, []queries.ListUptimeHourlyRow{
		{Hour: ts(hour), ChecksOk: 3, ChecksFailed: 1, ChecksSkipped: 2, LatencySumMs: 600, LatencyMaxMs: 400},
		{Hour: ts(hour.Add(time.Hour)), ChecksFailed: 2},
	}, nil)

	require.Len(t, h.Hours, 24)
	last, prev := h.Hours[23], h.Hours[22]
	assert.True(t, prev.Hour.Equal(hour))
	assert.Equal(t, 4, prev.Checks, "skipped checks are not counted")
	assert.Equal(t, 1, prev.Failed)
	assert.Equal(t, 200, *prev.AvgLatencyMs)
	assert.Equal(t, 400, *prev.MaxLatencyMs)
	assert.Nil(t, last.AvgLatencyMs, "no check answered")
	assert.Equal(t, 2, last.Failed)
}
