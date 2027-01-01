package environment

import (
	"testing"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// day is a stored day whose hours first to first+count-1 had conclusive checks.
func day(t time.Time, ok, failed int32, first, count int) queries.ListUptimeDailyRow {
	var mask int32
	for h := first; h < first+count; h++ {
		mask |= 1 << h
	}
	return queries.ListUptimeDailyRow{Day: pgtype.Date{Time: startOfDay(t), Valid: true}, ChecksOk: ok, ChecksFailed: failed, MonitoredHoursMask: mask}
}

func TestUptimeHistoryCountsDowntimeFromIncidents(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	yesterday := now.AddDate(0, 0, -1)
	resolved := time.Date(2027, 1, 9, 1, 0, 0, 0, time.UTC)

	h := buildUptimeHistory(now, now, now,
		[]queries.ListUptimeDailyRow{day(yesterday, 280, 8, 0, 24), day(now, 140, 0, 0, 13)},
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

	// Monitored: the incident's hour on Jan 8, all of Jan 9 and half of
	// today (the 13th stored hour is capped at now), two hours down.
	assert.InDelta(t, 0.0, *h.Days[87].Availability, 1e-9)
	require.NotNil(t, h.Availability30d)
	assert.InDelta(t, 1-2.0/37, *h.Availability30d, 1e-9)
	assert.InDelta(t, *h.Availability30d, *h.Availability90d, 1e-9)

	require.Len(t, h.Incidents, 1)
	assert.Equal(t, 7200, h.Incidents[0].DurationSeconds)
}

func TestUptimeHistoryRunsOpenIncidentsUntilNow(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	h := buildUptimeHistory(now, now, now,
		[]queries.ListUptimeDailyRow{day(now, 100, 20, 0, 12)},
		nil,
		[]queries.ListUptimeIncidentsRow{{ID: 4, StartedAt: ts(now.Add(-30 * time.Minute))}},
	)
	assert.Equal(t, 1800, h.Incidents[0].DurationSeconds)
	assert.Nil(t, h.Incidents[0].ResolvedAt)
	assert.InDelta(t, 1-0.5/12, *h.Days[89].Availability, 1e-9, "today counts only the hours so far")
}

func TestUptimeHistoryWithoutChecksHasNoAvailability(t *testing.T) {
	h := buildUptimeHistory(time.Now(), time.Now(), time.Now(), nil, nil, nil)
	assert.Nil(t, h.Availability30d)
	assert.Nil(t, h.Availability90d)
	assert.Empty(t, h.Incidents)
	assert.Len(t, h.Hours, 24)
}

func TestUptimeHistoryAveragesLatencyPerHour(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 30, 0, 0, time.UTC)
	hour := time.Date(2027, 1, 10, 11, 0, 0, 0, time.UTC)
	h := buildUptimeHistory(now, now, now, nil, []queries.ListUptimeHourlyRow{
		{Hour: ts(hour), ChecksOk: 3, ChecksFailed: 1, ChecksSkipped: 2, ChecksAnswered: 3, LatencySumMs: 600, LatencyMaxMs: 400},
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

func TestUptimeHistoryCountsOnlyMonitoredHours(t *testing.T) {
	// Monitoring began at 23:00 and the shop was down for half that hour.
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	first := time.Date(2027, 1, 9, 23, 0, 0, 0, time.UTC)
	h := buildUptimeHistory(now, now, now,
		[]queries.ListUptimeDailyRow{day(first, 4, 3, 23, 1)},
		nil,
		[]queries.ListUptimeIncidentsRow{{ID: 1, StartedAt: ts(first), ResolvedAt: ts(first.Add(30 * time.Minute))}},
	)
	require.NotNil(t, h.Days[88].Availability)
	assert.InDelta(t, 0.5, *h.Days[88].Availability, 1e-9)
}

func TestUptimeHistoryListsNewestIncidentsButCountsAll(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	rows := make([]queries.ListUptimeIncidentsRow, 0, uptimeIncidentsMax+1)
	for i := range uptimeIncidentsMax + 1 {
		start := now.Add(-time.Duration(i+1) * 5 * time.Minute)
		rows = append(rows, queries.ListUptimeIncidentsRow{ID: int32(i + 1), StartedAt: ts(start), ResolvedAt: ts(start.Add(time.Minute))})
	}
	h := buildUptimeHistory(now, now, now, []queries.ListUptimeDailyRow{day(now, 100, 100, 0, 12)}, nil, rows)
	assert.Len(t, h.Incidents, uptimeIncidentsMax)
	assert.Equal(t, uptimeIncidentsMax+1, h.IncidentCount)
	assert.Equal(t, (uptimeIncidentsMax+1)*60, h.Days[89].DowntimeSeconds, "the oldest outage still counts as downtime")
}

func TestUptimeHistoryHidesRawErrors(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	raw := `Get "https://user:secret@shop.example/api": dial tcp: connection refused`
	known := "timeout"
	h := buildUptimeHistory(now, now, now, nil, nil, []queries.ListUptimeIncidentsRow{
		{ID: 1, StartedAt: ts(now.Add(-time.Hour)), Error: &raw},
		{ID: 2, StartedAt: ts(now.Add(-2 * time.Hour)), Error: &known},
	})
	require.NotNil(t, h.Incidents[0].Error)
	assert.NotContains(t, *h.Incidents[0].Error, "secret")
	assert.Equal(t, "timeout", *h.Incidents[1].Error)
	assert.Nil(t, h.Incidents[0].StatusCode)
}

func TestUptimeHistoryKeepsHealthyHoursNextToAnOlderOutage(t *testing.T) {
	// An outage from before the rollups existed covers 00:00-08:00, then
	// eight checked, healthy hours follow.
	now := time.Date(2027, 1, 10, 16, 0, 0, 0, time.UTC)
	h := buildUptimeHistory(now, now, now,
		[]queries.ListUptimeDailyRow{day(now, 96, 0, 8, 8)},
		nil,
		[]queries.ListUptimeIncidentsRow{{ID: 1, StartedAt: ts(startOfDay(now)), ResolvedAt: ts(startOfDay(now).Add(8 * time.Hour))}},
	)
	require.NotNil(t, h.Days[89].Availability)
	assert.InDelta(t, 0.5, *h.Days[89].Availability, 1e-9)
}

func TestUptimeHistoryEndsOpenOutagesAtTheLastCheck(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	lastCheck := now.Add(-time.Hour)
	h := buildUptimeHistory(now, lastCheck, now, nil, nil,
		[]queries.ListUptimeIncidentsRow{{ID: 1, StartedAt: ts(now.Add(-2 * time.Hour))}},
	)
	assert.Equal(t, 3600, h.Incidents[0].DurationSeconds)
	assert.Equal(t, 3600, h.Days[89].DowntimeSeconds)
}

func TestUptimeHistoryDoesNotCountPausedTimeAsUptime(t *testing.T) {
	// Down from 10:00, last (failed) check at 10:05, then checks switched
	// off. At 12:00 the 10:00 hour is marked as checked, but only its first
	// five minutes were observed, and all of them were down.
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	lastCheck := time.Date(2027, 1, 10, 10, 5, 0, 0, time.UTC)
	h := buildUptimeHistory(now, lastCheck, now,
		[]queries.ListUptimeDailyRow{{Day: pgtype.Date{Time: startOfDay(now), Valid: true}, ChecksFailed: 2, MonitoredHoursMask: 1 << 10}},
		nil,
		[]queries.ListUptimeIncidentsRow{{ID: 1, StartedAt: ts(time.Date(2027, 1, 10, 10, 0, 0, 0, time.UTC))}},
	)
	today := h.Days[89]
	assert.Equal(t, 300, today.DowntimeSeconds)
	if assert.NotNil(t, today.Availability) {
		assert.InDelta(t, 0, *today.Availability, 1e-9)
	}
}

func TestUptimeHistoryDoesNotCountAPauseInsideAnOutageAsDowntime(t *testing.T) {
	// Down from 08:00. Checks ran 08:00-10:00, were paused 10:00-14:00 and
	// ran again (still down) 14:00-16:00: only the four checked hours count.
	now := time.Date(2027, 1, 10, 16, 0, 0, 0, time.UTC)
	mask := int32(1<<8 | 1<<9 | 1<<14 | 1<<15)
	h := buildUptimeHistory(now, now, startOfDay(now).AddDate(0, 0, -1),
		[]queries.ListUptimeDailyRow{
			day(now.AddDate(0, 0, -1), 288, 0, 0, 24),
			{Day: pgtype.Date{Time: startOfDay(now), Valid: true}, ChecksOk: 96, ChecksFailed: 48, MonitoredHoursMask: mask | 0xff},
		},
		nil,
		[]queries.ListUptimeIncidentsRow{{ID: 1, StartedAt: ts(startOfDay(now).Add(8 * time.Hour))}},
	)
	today := h.Days[89]
	assert.Equal(t, 4*3600, today.DowntimeSeconds)
	require.NotNil(t, today.Availability)
	// Watched: 00:00-10:00 and 14:00-16:00 = 12 hours, 4 of them down.
	assert.InDelta(t, 8.0/12, *today.Availability, 1e-9)
}

func TestUptimeHistoryKeepsAnOutageFromBeforeHistoryWithOnlySkippedChecksSince(t *testing.T) {
	// Down 06:00-08:00 before the upgrade at 09:00; the only check since was
	// skipped, so today's row has no checked hour. The outage still counts.
	now := time.Date(2027, 1, 10, 9, 30, 0, 0, time.UTC)
	since := time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)
	h := buildUptimeHistory(now, now, since,
		[]queries.ListUptimeDailyRow{{Day: pgtype.Date{Time: startOfDay(now), Valid: true}}},
		nil,
		[]queries.ListUptimeIncidentsRow{{ID: 1, StartedAt: ts(since.Add(-3 * time.Hour)), ResolvedAt: ts(since.Add(-time.Hour))}},
	)
	assert.Equal(t, 2*3600, h.Days[89].DowntimeSeconds)
}

func TestUptimeHistoryStopsCountingAnUncheckedHourWhenHistoryStarts(t *testing.T) {
	// Down since 09:00; history starts at 10:05 and every check in the rest
	// of the 10:00 hour is skipped. Only 09:00-10:05 counts.
	now := time.Date(2027, 1, 10, 10, 50, 0, 0, time.UTC)
	since := time.Date(2027, 1, 10, 10, 5, 0, 0, time.UTC)
	h := buildUptimeHistory(now, now, since,
		[]queries.ListUptimeDailyRow{{Day: pgtype.Date{Time: startOfDay(now), Valid: true}}},
		nil,
		[]queries.ListUptimeIncidentsRow{{ID: 1, StartedAt: ts(time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))}},
	)
	assert.Equal(t, 65*60, h.Days[89].DowntimeSeconds)
}
