package uptime

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateInterval(t *testing.T) {
	assert.NoError(t, ValidateInterval(nil))
	for _, seconds := range IntervalChoices {
		assert.NoError(t, ValidateInterval(&seconds))
	}
	bad := 30
	assert.ErrorIs(t, ValidateInterval(&bad), ErrInvalidInterval)
}

func TestMaintenanceNormalize(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	reason := "  Shopware update  "
	m, err := Maintenance{StartsAt: now.Add(time.Hour + 30*time.Second), EndsAt: now.Add(3 * time.Hour), Reason: &reason}.Normalize(now)
	require.NoError(t, err)
	assert.True(t, m.StartsAt.Equal(now.Add(time.Hour)), "cut to the minute")
	assert.Equal(t, "Shopware update", *m.Reason)

	empty := " "
	m, err = Maintenance{StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour), Reason: &empty}.Normalize(now)
	require.NoError(t, err, "a window that is already running can be added")
	assert.Nil(t, m.Reason)

	long := strings.Repeat("x", MaxMaintenanceReason+1)
	for name, window := range map[string]Maintenance{
		"end before start": {StartsAt: now.Add(2 * time.Hour), EndsAt: now.Add(time.Hour)},
		"already ended":    {StartsAt: now.Add(-2 * time.Hour), EndsAt: now.Add(-time.Hour)},
		"too long":         {StartsAt: now, EndsAt: now.Add(8 * 24 * time.Hour)},
		"too far ahead":    {StartsAt: now.Add(400 * 24 * time.Hour), EndsAt: now.Add(401 * 24 * time.Hour)},
		"reason too long":  {StartsAt: now, EndsAt: now.Add(time.Hour), Reason: &long},
	} {
		_, err := window.Normalize(now)
		assert.ErrorIs(t, err, ErrInvalidMaintenance, name)
	}
}
