package handler

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/friendsofshopware/shopmon/api/internal/access"
	"github.com/friendsofshopware/shopmon/api/internal/auth"
	"github.com/friendsofshopware/shopmon/api/internal/catalog"
	"github.com/friendsofshopware/shopmon/api/internal/dashboard"
	"github.com/friendsofshopware/shopmon/api/internal/deployment"
	"github.com/friendsofshopware/shopmon/api/internal/httputil"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring"
	"github.com/friendsofshopware/shopmon/api/internal/notification"
	"github.com/friendsofshopware/shopmon/api/internal/organization/destination"
	organizationsso "github.com/friendsofshopware/shopmon/api/internal/organization/sso"
	"github.com/friendsofshopware/shopmon/api/internal/packagesmirror"
	accountread "github.com/friendsofshopware/shopmon/api/internal/readmodel/account"
	adminread "github.com/friendsofshopware/shopmon/api/internal/readmodel/admin"
	advisoryread "github.com/friendsofshopware/shopmon/api/internal/readmodel/advisory"
	environmentread "github.com/friendsofshopware/shopmon/api/internal/readmodel/environment"
	"github.com/friendsofshopware/shopmon/api/internal/suppression"
)

// AdvisorySyncDispatcher enqueues a Packagist advisory sync job.
type AdvisorySyncDispatcher interface {
	EnqueueComposerAdvisorySync(ctx context.Context) error
}

type DatabaseHealth interface {
	Ping(ctx context.Context) error
}

// InstanceFeatures is the transport-facing projection of instance-wide
// feature flags. Keeping this small prevents the handler from depending on the
// complete environment configuration.
type InstanceFeatures struct {
	RegistrationEnabled  bool
	GithubAuthEnabled    bool
	SitespeedEnabled     bool
	PackageMirrorEnabled bool
}

// Dependencies is the HTTP composition boundary. Business operations are
// exposed as capability services and query-side read models; raw persistence,
// queues, mail, storage, and cache clients remain outside the handler package.
type Dependencies struct {
	Database      DatabaseHealth
	Features      InstanceFeatures
	Monitoring    *monitoring.Service
	Notifications *notification.Service
	Packages      *packagesmirror.Service
	Deployments   *deployment.Service
	Catalog       *catalog.Service
	SSO           *organizationsso.Service
	Destinations  *destination.Service
	Dashboards    *dashboard.Service
	Account       *accountread.Service
	Admin         *adminread.Service
	Environments  *environmentread.Service
	Advisories    *advisoryread.Service
	AdvisorySync  AdvisorySyncDispatcher
	Suppressions  *suppression.Service
}

type Handler struct {
	database      DatabaseHealth
	features      InstanceFeatures
	monitoring    *monitoring.Service
	notifications *notification.Service
	packages      *packagesmirror.Service
	deployments   *deployment.Service
	catalog       *catalog.Service
	sso           *organizationsso.Service
	destinations  *destination.Service
	dashboards    *dashboard.Service
	account       *accountread.Service
	admin         *adminread.Service
	environments  *environmentread.Service
	advisories    *advisoryread.Service
	advisorySync  AdvisorySyncDispatcher
	suppressions  *suppression.Service
}

func New(dependencies Dependencies) *Handler {
	return &Handler{
		database:      dependencies.Database,
		features:      dependencies.Features,
		monitoring:    dependencies.Monitoring,
		notifications: dependencies.Notifications,
		packages:      dependencies.Packages,
		deployments:   dependencies.Deployments,
		catalog:       dependencies.Catalog,
		sso:           dependencies.SSO,
		destinations:  dependencies.Destinations,
		dashboards:    dependencies.Dashboards,
		account:       dependencies.Account,
		admin:         dependencies.Admin,
		environments:  dependencies.Environments,
		advisories:    dependencies.Advisories,
		advisorySync:  dependencies.AdvisorySync,
		suppressions:  dependencies.Suppressions,
	}
}

func (h *Handler) requireUser(ctx context.Context) (*access.User, error) {
	user := access.UserFromContext(ctx)
	if user == nil {
		return nil, huma.Error401Unauthorized("unauthorized")
	}
	return user, nil
}

// requireRecentSignIn guards sensitive actions with the same check, and the
// same answer for the client, as the auth endpoints.
// errManagerRequired is returned for shop actions that only organization
// owners and admins may take.
const errManagerRequired = "only organization owners and admins can do this"

func requireRecentSignIn(ctx context.Context) error {
	principal := access.PrincipalFromContext(ctx)
	if principal == nil {
		return huma.Error401Unauthorized("unauthorized")
	}
	return auth.RequireRecentSignIn(principal)
}

func (h *Handler) requireAdmin(ctx context.Context) (*access.User, error) {
	user, err := h.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	if user.Role != "admin" {
		return nil, huma.Error403Forbidden(httputil.MsgAdminRequired)
	}
	return user, nil
}
