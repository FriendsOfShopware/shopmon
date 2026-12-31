package auth

import (
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/friendsofshopware/shopmon/api/internal/access"
)

// reauthWindow is how recently the user must have signed in to run a
// sensitive action, such as changing how they sign in or deleting data. A
// stolen or long-lived session token alone must not be enough for these.
const reauthWindow = 10 * time.Minute

// ReauthRequiredHeader marks a 403 that the client can fix by signing in
// again. The frontend keys off this header to show one shared prompt.
const ReauthRequiredHeader = "X-Shopmon-Reauth-Required"

const (
	errReauthRequired      = "recent sign-in required"
	errNotWhileImpersonate = "not allowed while impersonating a user"
)

// requireRecentSignIn guards sensitive actions. It refuses sessions older than
// reauthWindow, and refuses impersonation sessions outright, because an admin
// acting as a user must not take over that user's account.
func requireRecentSignIn(principal *access.Principal) error {
	if principal.Session.ImpersonatedBy != nil {
		return huma.Error403Forbidden(errNotWhileImpersonate)
	}
	if time.Since(principal.Session.CreatedAt) > reauthWindow {
		return huma.ErrorWithHeaders(
			huma.Error403Forbidden(errReauthRequired),
			http.Header{ReauthRequiredHeader: []string{"1"}},
		)
	}
	return nil
}
