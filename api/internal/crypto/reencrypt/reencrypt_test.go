package reencrypt_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/friendsofshopware/shopmon/api/internal/crypto"
	"github.com/friendsofshopware/shopmon/api/internal/crypto/reencrypt"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
)

const secret = "test-secret-key-32-bytes-long!!!"

// Values in the legacy format, sealed with secret as the raw AES key.
const (
	legacyClientSecret = "wGh9c1ttBTckXWp93jDj2w==:SZ90OutRtB2qF3nr6rMLEcaCJ1FMZP0JEoZatyoGXg=="
	legacyDSN          = "RJGwKM4c0Vdm3TbADa3vbA==:Fks7JKr0SwoyrmHxeLLzevQSNVaA2v4dJfNSxOkEru4McZPTaaI27XhaCcYC"
)

func TestRunReencryptsLegacySecrets(t *testing.T) {
	env := testutil.Setup(t)
	ctx := t.Context()
	env.SeedUser(t, "user-1", "Owner", "owner@example.com", "user")
	env.SeedOrganization(t, "org-1", "Org", "org", "user-1")
	shopID := env.SeedShop(t, "org-1", "Shop")
	legacyEnv := env.SeedEnvironment(t, "org-1", shopID, "Legacy", "https://legacy.example")
	brokenEnv := env.SeedEnvironment(t, "org-1", shopID, "Broken", "https://broken.example")

	current, err := crypto.Encrypt("already-current", secret)
	require.NoError(t, err)
	_, err = env.Pool.Exec(ctx, `UPDATE environment SET client_secret = $1 WHERE id = $2`, legacyClientSecret, legacyEnv)
	require.NoError(t, err)
	_, err = env.Pool.Exec(ctx, `UPDATE environment SET client_secret = 'AAAAAAAAAAAAAAAAAAAAAA==:AAAA' WHERE id = $1`, brokenEnv)
	require.NoError(t, err)
	_, err = env.Pool.Exec(ctx, `INSERT INTO notification_destination (id, organization_id, name, dsn) VALUES ('d-legacy', 'org-1', 'Legacy', $1), ('d-current', 'org-1', 'Current', $2)`, legacyDSN, current)
	require.NoError(t, err)

	results, err := reencrypt.Run(ctx, env.Pool, secret)
	require.NoError(t, err)
	assert.Equal(t, []reencrypt.Result{
		{Column: "environment.client_secret", Reencrypted: 1, Failed: 1},
		{Column: "notification_destination.dsn", Reencrypted: 1},
	}, results)

	read := func(query string, args ...any) string {
		var value string
		require.NoError(t, env.Pool.QueryRow(ctx, query, args...).Scan(&value))
		return value
	}
	clientSecret := read(`SELECT client_secret FROM environment WHERE id = $1`, legacyEnv)
	assert.False(t, crypto.IsLegacy(clientSecret))
	plaintext, err := crypto.Decrypt(clientSecret, secret)
	require.NoError(t, err)
	assert.Equal(t, "client-secret-1", plaintext)

	dsn := read(`SELECT dsn FROM notification_destination WHERE id = 'd-legacy'`)
	plaintext, err = crypto.Decrypt(dsn, secret)
	require.NoError(t, err)
	assert.Equal(t, "slack://default?webhook_url=x", plaintext)

	// Values it cannot decrypt, or that are already current, stay untouched.
	assert.Equal(t, "AAAAAAAAAAAAAAAAAAAAAA==:AAAA", read(`SELECT client_secret FROM environment WHERE id = $1`, brokenEnv))
	assert.Equal(t, current, read(`SELECT dsn FROM notification_destination WHERE id = 'd-current'`))

	// A second run finds nothing left to do.
	results, err = reencrypt.Run(ctx, env.Pool, secret)
	require.NoError(t, err)
	assert.Equal(t, 0, results[0].Reencrypted+results[1].Reencrypted)
}
