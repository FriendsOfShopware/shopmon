package postgres_test

import (
	"testing"

	"github.com/friendsofshopware/shopmon/api/internal/identity/passkey"
	"github.com/friendsofshopware/shopmon/api/internal/identity/passkey/postgres"
	"github.com/friendsofshopware/shopmon/api/internal/testutil"
	"github.com/stretchr/testify/require"
)

// A registration that loses the race against another one with the same
// credential ID must still report the duplicate, not a generic failure.
func TestCreateReportsDuplicateCredentialID(t *testing.T) {
	env := testutil.SetupDB(t)
	env.SeedUser(t, "user-1", "One", "one@example.com", "user")
	env.SeedUser(t, "user-2", "Two", "two@example.com", "user")
	repository := postgres.NewRepository(env.Queries)

	stored := passkey.StoredPasskey{
		ID: "passkey-1", UserID: "user-1", CredentialID: "Y3JlZGVudGlhbA", PublicKey: "a2V5", DeviceType: "single_device",
	}
	require.NoError(t, repository.Create(t.Context(), stored))

	stored.ID, stored.UserID = "passkey-2", "user-2"
	require.ErrorIs(t, repository.Create(t.Context(), stored), passkey.ErrDuplicate)
}
