package testdb

import (
	"net/url"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplaceDatabaseStripsQueryOverrides(t *testing.T) {
	got, err := replaceDatabase("postgres://test:test@127.0.0.1:5432/postgres?sslmode=disable&dbname=postgres&database=other&DBNAME=upper", "shopmon_slot_abc_0")
	require.NoError(t, err)

	parsed, err := url.Parse(got)
	require.NoError(t, err)
	assert.Equal(t, "/shopmon_slot_abc_0", parsed.Path)
	assert.Equal(t, "disable", parsed.Query().Get("sslmode"))
	assert.Empty(t, parsed.Query().Get("dbname"))
	assert.Empty(t, parsed.Query().Get("database"))
	assert.Empty(t, parsed.Query().Get("DBNAME"))
}

func TestStateDirIsUserPrivate(t *testing.T) {
	dir, err := testdbStateDir()
	require.NoError(t, err)

	info, err := os.Lstat(dir)
	require.NoError(t, err)
	assert.True(t, info.IsDir())
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
}
