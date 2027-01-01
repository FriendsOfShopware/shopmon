package testutil

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/access"
	"github.com/friendsofshopware/shopmon/api/internal/apirouter"
	"github.com/friendsofshopware/shopmon/api/internal/audit"
	auditpostgres "github.com/friendsofshopware/shopmon/api/internal/audit/postgres"
	"github.com/friendsofshopware/shopmon/api/internal/auth"
	"github.com/friendsofshopware/shopmon/api/internal/catalog"
	catalogpostgres "github.com/friendsofshopware/shopmon/api/internal/catalog/postgres"
	catalogshopware "github.com/friendsofshopware/shopmon/api/internal/catalog/shopware"
	"github.com/friendsofshopware/shopmon/api/internal/config"
	"github.com/friendsofshopware/shopmon/api/internal/dashboard"
	dashboardpostgres "github.com/friendsofshopware/shopmon/api/internal/dashboard/postgres"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/deployment"
	deploymentpostgres "github.com/friendsofshopware/shopmon/api/internal/deployment/postgres"
	deploymentqueue "github.com/friendsofshopware/shopmon/api/internal/deployment/queue"
	"github.com/friendsofshopware/shopmon/api/internal/handler"
	"github.com/friendsofshopware/shopmon/api/internal/httputil"
	"github.com/friendsofshopware/shopmon/api/internal/identity"
	credentialmail "github.com/friendsofshopware/shopmon/api/internal/identity/credentialmail"
	identitypasskey "github.com/friendsofshopware/shopmon/api/internal/identity/passkey"
	passkeypostgres "github.com/friendsofshopware/shopmon/api/internal/identity/passkey/postgres"
	identitypostgres "github.com/friendsofshopware/shopmon/api/internal/identity/postgres"
	"github.com/friendsofshopware/shopmon/api/internal/jobs"
	"github.com/friendsofshopware/shopmon/api/internal/mail"
	"github.com/friendsofshopware/shopmon/api/internal/middleware"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring"
	monitoringpostgres "github.com/friendsofshopware/shopmon/api/internal/monitoring/postgres"
	monitoringqueue "github.com/friendsofshopware/shopmon/api/internal/monitoring/queue"
	monitoringshopware "github.com/friendsofshopware/shopmon/api/internal/monitoring/shopware"
	"github.com/friendsofshopware/shopmon/api/internal/notification"
	notificationpostgres "github.com/friendsofshopware/shopmon/api/internal/notification/postgres"
	"github.com/friendsofshopware/shopmon/api/internal/organization"
	"github.com/friendsofshopware/shopmon/api/internal/organization/destination"
	destinationpostgres "github.com/friendsofshopware/shopmon/api/internal/organization/destination/postgres"
	organizationmail "github.com/friendsofshopware/shopmon/api/internal/organization/invitationmail"
	organizationpostgres "github.com/friendsofshopware/shopmon/api/internal/organization/postgres"
	organizationsso "github.com/friendsofshopware/shopmon/api/internal/organization/sso"
	ssooidc "github.com/friendsofshopware/shopmon/api/internal/organization/sso/oidc"
	ssopostgres "github.com/friendsofshopware/shopmon/api/internal/organization/sso/postgres"
	"github.com/friendsofshopware/shopmon/api/internal/packagesmirror"
	packagesapi "github.com/friendsofshopware/shopmon/api/internal/packagesmirror/packagesapi"
	packagespostgres "github.com/friendsofshopware/shopmon/api/internal/packagesmirror/postgres"
	accountread "github.com/friendsofshopware/shopmon/api/internal/readmodel/account"
	adminread "github.com/friendsofshopware/shopmon/api/internal/readmodel/admin"
	advisoryread "github.com/friendsofshopware/shopmon/api/internal/readmodel/advisory"
	environmentread "github.com/friendsofshopware/shopmon/api/internal/readmodel/environment"
	"github.com/friendsofshopware/shopmon/api/internal/shopware"
	"github.com/friendsofshopware/shopmon/api/internal/shopwareaccount"
	"github.com/friendsofshopware/shopmon/api/internal/suppression"
	suppressionpostgres "github.com/friendsofshopware/shopmon/api/internal/suppression/postgres"
	"github.com/friendsofshopware/shopmon/api/internal/testutil/testdb"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	gomailer "github.com/shyim/go-mailer"
	"github.com/shyim/go-mailer/mailertest"
	goqueue "github.com/shyim/go-queue"
	"golang.org/x/crypto/bcrypt"
)

func init() {
	// Guard both http.DefaultTransport and httputil's SSRF-safe/secret clients
	// so tests importing testutil can never make accidental live network calls
	// to external hosts. Loopback requests (local httptest.Server mocks) and
	// explicit MockHTTPTransport overrides are allowed.
	guard := &outgoingHTTPGuard{base: http.DefaultTransport}
	http.DefaultTransport = guard
	httputil.SetTestTransportWrapper(func(base http.RoundTripper) http.RoundTripper {
		return &guardedTransport{guard: guard, base: base}
	})
	// Shop mocks run on loopback httptest servers, which production blocks
	// unless ALLOW_PRIVATE_SHOP_URLS is set.
	shopware.AllowPrivateNetworks(true)
}

type outgoingHTTPGuard struct {
	base http.RoundTripper

	mu       sync.RWMutex
	override http.RoundTripper
}

func (g *outgoingHTTPGuard) roundTripWithBase(req *http.Request, base http.RoundTripper) (*http.Response, error) {
	isLoopback := req.URL != nil && httputil.IsLoopbackURL(req.URL.String())
	if isLoopback {
		return base.RoundTrip(req)
	}

	g.mu.RLock()
	override := g.override
	g.mu.RUnlock()
	if override != nil {
		return override.RoundTrip(req)
	}

	target := "<nil>"
	if req.URL != nil {
		target = req.URL.Redacted()
	}
	return nil, fmt.Errorf("blocked non-loopback outgoing HTTP request in test: %s %s", req.Method, target)
}

func (g *outgoingHTTPGuard) RoundTrip(req *http.Request) (*http.Response, error) {
	return g.roundTripWithBase(req, g.base)
}

type guardedTransport struct {
	guard *outgoingHTTPGuard
	base  http.RoundTripper
}

func (t *guardedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.guard.roundTripWithBase(req, t.base)
}

// RoundTripFunc adapts a function to http.RoundTripper for inline HTTP mocks.
type RoundTripFunc func(*http.Request) (*http.Response, error)

func (f RoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// MockHTTPTransport routes non-loopback outgoing HTTP requests on
// http.DefaultTransport (including httputil.NewHTTPClient, NewSSRFSafeHTTPClient,
// NewSecretHTTPClient, and ClientForURL) through rt for the duration of t.
// Loopback requests continue to hit each client's underlying transport.
func MockHTTPTransport(t *testing.T, rt http.RoundTripper) {
	t.Helper()
	guard, ok := http.DefaultTransport.(*outgoingHTTPGuard)
	if !ok {
		t.Fatalf("http.DefaultTransport is not wrapped by testutil guard")
	}
	guard.mu.Lock()
	prev := guard.override
	guard.override = rt
	guard.mu.Unlock()
	t.Cleanup(func() {
		guard.mu.Lock()
		guard.override = prev
		guard.mu.Unlock()
	})
}

// TestEnv holds all test dependencies.
type TestEnv struct {
	Pool    *pgxpool.Pool
	Queries *queries.Queries
	Handler *handler.Handler
	Server  *httptest.Server
	Cfg     *config.Config
	// Mail captures every email sent during the test, in place of real
	// delivery. Use the mailertest assertion helpers against it.
	Mail *mailertest.RecordingTransport
	// Destinations captures notification posts in place of real delivery.
	Destinations *DestinationRecorder
	// DNS answers TXT lookups (SSO domain verification) in place of real DNS.
	DNS *FakeTXTResolver
}

// FakeTXTResolver serves DNS TXT records from memory. Names without records
// return an error, like a missing DNS name would.
type FakeTXTResolver struct {
	mu      sync.Mutex
	records map[string][]string
}

func NewFakeTXTResolver() *FakeTXTResolver {
	return &FakeTXTResolver{records: make(map[string][]string)}
}

// SetTXT replaces the TXT records published at name.
func (r *FakeTXTResolver) SetTXT(name string, values ...string) {
	r.mu.Lock()
	r.records[name] = values
	r.mu.Unlock()
}

func (r *FakeTXTResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	values, ok := r.records[name]
	if !ok {
		return nil, fmt.Errorf("lookup %s: no such host", name)
	}
	return append([]string(nil), values...), nil
}

func (r *FakeTXTResolver) Reset() {
	r.mu.Lock()
	clear(r.records)
	r.mu.Unlock()
}

// DestinationRecorder records notification posts. Set Err to simulate delivery
// rejecting the message.
type DestinationRecorder struct {
	mu    sync.Mutex
	Posts []DestinationPost
	Err   error
}

type DestinationPost struct {
	DSN  string
	Text string
}

func (r *DestinationRecorder) Post(_ context.Context, dsn, text string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return r.Err
	}
	r.Posts = append(r.Posts, DestinationPost{DSN: dsn, Text: text})
	return nil
}

// swappableMailTransport delegates to the active per-test RecordingTransport so
// a reused default HTTP server still isolates captured emails per test.
type swappableMailTransport struct {
	mu      sync.RWMutex
	current *mailertest.RecordingTransport
}

func (s *swappableMailTransport) set(rec *mailertest.RecordingTransport) {
	s.mu.Lock()
	s.current = rec
	s.mu.Unlock()
}

func (s *swappableMailTransport) Send(ctx context.Context, msg gomailer.RawMessage, envelope *gomailer.Envelope) (*gomailer.SentMessage, error) {
	s.mu.RLock()
	rec := s.current
	s.mu.RUnlock()
	return rec.Send(ctx, msg, envelope)
}

func (s *swappableMailTransport) String() string {
	return "recording://testutil"
}

// swappableDestinationPoster delegates to the active per-test DestinationRecorder.
type swappableDestinationPoster struct {
	mu      sync.RWMutex
	current *DestinationRecorder
}

func (s *swappableDestinationPoster) set(rec *DestinationRecorder) {
	s.mu.Lock()
	s.current = rec
	s.mu.Unlock()
}

func (s *swappableDestinationPoster) Post(ctx context.Context, dsn, text string) error {
	s.mu.RLock()
	rec := s.current
	s.mu.RUnlock()
	return rec.Post(ctx, dsn, text)
}

// memStateStore is an in-memory consume-once state store matching the semantics
// of redisstate.Store (JSON round-trip + TTL + atomic Get-and-Delete), avoiding
// per-package Redis testcontainers and per-test FLUSHALL round trips.
type memStateStore struct {
	mu      sync.Mutex
	entries map[string]memStateEntry
}

type memStateEntry struct {
	data      []byte
	expiresAt time.Time
}

func newMemStateStore() *memStateStore {
	return &memStateStore{entries: make(map[string]memStateEntry)}
}

func (s *memStateStore) Set(_ context.Context, key string, value any, ttl time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("marshal identity state: %w", err)
	}
	s.mu.Lock()
	s.entries[key] = memStateEntry{
		data:      data,
		expiresAt: time.Now().Add(ttl),
	}
	s.mu.Unlock()
	return nil
}

func (s *memStateStore) Get(_ context.Context, key string, destination any) error {
	s.mu.Lock()
	entry, ok := s.entries[key]
	delete(s.entries, key)
	s.mu.Unlock()
	if !ok || (!entry.expiresAt.IsZero() && time.Now().After(entry.expiresAt)) {
		return errors.New("consume identity state: key not found or expired")
	}
	if err := json.Unmarshal(entry.data, destination); err != nil {
		return fmt.Errorf("decode identity state: %w", err)
	}
	return nil
}

func (s *memStateStore) Reset() {
	s.mu.Lock()
	clear(s.entries)
	s.mu.Unlock()
}

type reusableHarness struct {
	pool         *pgxpool.Pool
	queries      *queries.Queries
	handler      *handler.Handler
	server       *httptest.Server
	cfg          *config.Config
	mail         *swappableMailTransport
	destinations *swappableDestinationPoster
	state        *memStateStore
	dns          *FakeTXTResolver
	credentials  *identity.CredentialService
	resetLimit   func()
}

var (
	defaultHarnessOnce sync.Once
	defaultHarness     *reusableHarness
	defaultHarnessErr  error
)

func defaultConfig() *config.Config {
	return &config.Config{
		AppSecret:         "test-secret-key-32-bytes-long!!!", // 32 bytes for AES-256
		FrontendURL:       "http://localhost:3000",
		MailFrom:          "test@shopmon.io",
		WebAuthnRPID:      "localhost",
		WebAuthnRPName:    "Shopmon",
		WebAuthnRPOrigins: []string{"http://localhost:3000"},
		// Production always mounts the auth rate limiter. Use a high cap so
		// ordinary tests are not 429'd; tight-cap tests override this.
		AuthRateLimitMax: 10_000,
		// Matches the production default, so stored uptime is shown.
		UptimeEnabled: true,
	}
}

func buildHarness(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config) (*reusableHarness, error) {
	q := queries.New(pool)

	mailTransport := &swappableMailTransport{current: mailertest.NewRecordingTransport("")}
	destPoster := &swappableDestinationPoster{current: &DestinationRecorder{}}
	stateStore := newMemStateStore()
	dnsResolver := NewFakeTXTResolver()

	mailSender, err := mail.NewServiceWithTransport(mailTransport, "noreply@shopmon.test", "", cfg.FrontendURL)
	if err != nil {
		return nil, fmt.Errorf("create mail service: %w", err)
	}

	bus := goqueue.NewBus()
	// Handlers that enqueue work only need a transport: jobs.Dispatch supplies
	// the explicit route, so tests do not construct fake worker handlers.
	bus.AddTransport(jobs.TransportName, &noopTransport{})
	bus.AddTransport(jobs.ScrapeTransportName, &noopTransport{})
	organizationRepository := organizationpostgres.NewAuthorizationRepository(q)
	organizationAuthorizer := organization.NewAuthorizer(organizationRepository)
	organizationStore := organizationpostgres.NewRepository(pool, q)
	organizationMailer := organizationmail.New(mailSender, cfg.FrontendURL)
	organizationService := organization.NewService(organizationStore, organizationAuthorizer, organizationMailer)
	monitoringRepository := monitoringpostgres.NewRepository(pool, q)
	monitoringGateway := monitoringshopware.NewGateway(cfg.AppSecret)
	monitoringDispatcher := monitoringqueue.NewDispatcher(bus)
	monitoringService := monitoring.NewService(monitoringRepository, organizationAuthorizer, monitoringGateway, monitoringDispatcher, nil)
	monitoringService.SetUptimeDefaultInterval(cfg.UptimeInterval)
	notificationRepository := notificationpostgres.NewRepository(q)
	notificationService := notification.NewService(notificationRepository)
	packagesRepository := packagespostgres.NewShopRepository(q)
	packagesClient := packagesapi.NewClient(cfg.PackagesAPIURL, cfg.PackagesAPIToken, httputil.NewHTTPClient(httputil.WithTimeout(30*time.Second)))
	packagesService := packagesmirror.NewService(packagesRepository, organizationAuthorizer, packagesClient, packagesmirror.Config{
		BaseURL: cfg.PackagesAPIURL,
		Token:   cfg.PackagesAPIToken,
	})
	deploymentRepository := deploymentpostgres.NewRepository(pool, q)
	deploymentDispatcher := deploymentqueue.NewDispatcher(bus)
	deploymentService := deployment.NewService(deploymentRepository, organizationAuthorizer, nil, deploymentDispatcher, cfg.FrontendURL, cfg.DeploymentScrapeDelay)
	catalogRepository := catalogpostgres.NewVersionRepository(q)
	catalogGateway := catalogshopware.NewGateway(shopwareaccount.NewClient(cfg.ShopwareAPIURL, httputil.NewHTTPClient(httputil.WithTimeout(30*time.Second))))
	catalogService := catalog.NewService(catalogRepository, catalogGateway)
	accountReadModel := accountread.NewService(q)
	adminReadModel := adminread.NewService(q)
	advisoryReadModel := advisoryread.NewService(pool, q, nil)
	suppressionService := suppression.NewService(suppressionpostgres.NewRepository(pool, q), organizationAuthorizer)
	environmentReadModel := environmentread.NewService(q, organizationAuthorizer, cfg)
	jobDispatcher := jobs.NewDispatcher(bus)
	ssoRepository := ssopostgres.NewRepository(q)
	ssoGateway := ssooidc.NewGateway(15 * time.Second)
	ssoService := organizationsso.NewService(ssoRepository, organizationAuthorizer, ssoGateway, dnsResolver)
	identityAccountRepository := identitypostgres.NewAccountRepository(q)
	identityAccountService := identity.NewAccountService(identityAccountRepository).WithPasswordHashCost(bcrypt.MinCost)
	identityAdminRepository := identitypostgres.NewAdminRepository(pool, q)
	identityAdminService := identity.NewAdminService(identityAdminRepository)
	sessionLifecycleRepository := identitypostgres.NewSessionLifecycleRepository(q)
	sessionService := identity.NewSessionService(sessionLifecycleRepository)
	credentialRepository := identitypostgres.NewCredentialRepository(pool, q)
	credentialMailer := credentialmail.New(mailSender, cfg.FrontendURL)
	credentialService := identity.NewCredentialService(credentialRepository, sessionService, credentialMailer, identity.CredentialConfig{
		RegistrationEnabled: !cfg.DisableRegistration,
		PasswordHashCost:    bcrypt.MinCost,
	})
	federatedRepository := identitypostgres.NewFederatedRepository(pool, q)
	federatedService := identity.NewFederatedService(federatedRepository)
	passkeyRepository := passkeypostgres.NewRepository(q)
	passkeyService, err := identitypasskey.NewService(identitypasskey.Config{
		RPID: cfg.WebAuthnRPID, RPName: cfg.WebAuthnRPName, RPOrigins: cfg.WebAuthnRPOrigins,
	}, passkeyRepository, stateStore, sessionService, credentialMailer)
	if err != nil {
		return nil, fmt.Errorf("create passkey service: %w", err)
	}
	auditRepository := auditpostgres.NewRepository(q)
	auditService := audit.NewService(auditRepository)
	h := handler.New(handler.Dependencies{
		Database: pool,
		Features: handler.InstanceFeatures{
			RegistrationEnabled:  !cfg.DisableRegistration,
			GithubAuthEnabled:    cfg.GithubClientID != "" && cfg.GithubClientSecret != "",
			SitespeedEnabled:     cfg.SitespeedEndpoint != "",
			PackageMirrorEnabled: cfg.PackagesAPIURL != "" && cfg.PackagesAPIToken != "",
		},
		Monitoring:    monitoringService,
		Notifications: notificationService,
		Packages:      packagesService,
		Deployments:   deploymentService,
		Catalog:       catalogService,
		SSO:           ssoService,
		Destinations:  destination.NewService(destinationpostgres.NewRepository(q), organizationAuthorizer, destPoster, cfg.AppSecret),
		Dashboards:    dashboard.NewService(dashboardpostgres.NewRepository(pool, q), organizationAuthorizer),
		Account:       accountReadModel,
		Admin:         adminReadModel,
		Environments:  environmentReadModel,
		Advisories:    advisoryReadModel,
		Suppressions:  suppressionService,
		AdvisorySync:  jobDispatcher,
	})

	// Build chi router matching production setup
	r := chi.NewRouter()
	authHandler := auth.NewAuthHandler(auth.Dependencies{
		Organizations: organizationService,
		SSO:           ssoService,
		Accounts:      identityAccountService,
		AdminUsers:    identityAdminService,
		Credentials:   credentialService,
		Sessions:      sessionService,
		Federated:     federatedService,
		Passkeys:      passkeyService,
		Audit:         auditService,
		State:         stateStore,
		Config: auth.HandlerConfig{
			FrontendURL:        cfg.FrontendURL,
			GitHubClientID:     cfg.GithubClientID,
			GitHubClientSecret: cfg.GithubClientSecret,
		},
	})
	sessionRepository := identitypostgres.NewSessionRepository(q)
	sessionAuthenticator := identity.NewSessionAuthenticator(sessionRepository)

	resetLimit := func() {}
	r.Route("/api", func(apiRouter chi.Router) {
		apiRouter.Use(middleware.OptionalAuthMiddleware(sessionAuthenticator))

		opts := apirouter.Options{}
		if cfg.AuthRateLimitMax > 0 {
			rl := auth.NewRateLimiter(ctx, time.Minute, cfg.AuthRateLimitMax)
			resetLimit = rl.Reset
			opts.AuthRateLimit = auth.RateLimitMiddleware(rl)
		}
		apirouter.Mount(apiRouter, h, authHandler, opts)
	})

	srv := httptest.NewServer(r)
	return &reusableHarness{
		pool:         pool,
		queries:      q,
		handler:      h,
		server:       srv,
		cfg:          cfg,
		mail:         mailTransport,
		destinations: destPoster,
		state:        stateStore,
		dns:          dnsResolver,
		credentials:  credentialService,
		resetLimit:   resetLimit,
	}, nil
}

// SetupDB creates a lightweight TestEnv with only a clean database pool,
// queries, and default config (no HTTP server or Huma router). Prefer this in
// non-HTTP service/repository integration tests.
func SetupDB(t *testing.T) *TestEnv {
	t.Helper()
	pool := testdb.Setup(t)
	return &TestEnv{
		Pool:         pool,
		Queries:      queries.New(pool),
		Cfg:          defaultConfig(),
		Mail:         mailertest.NewRecordingTransport(""),
		Destinations: &DestinationRecorder{},
	}
}

// Setup creates a TestEnv backed by the shared Postgres pool and a clean slate
// of database tables and in-memory state. Optional cfgFn modifiers are applied
// to the config before building the handler.
//
// Calls without cfgFn reuse a package-level Huma router and httptest.Server
// (resetting per-test recorders, state store, lockouts, and rate limits) to
// avoid rebuilding OpenAPI schemas on every test.
func Setup(t *testing.T, cfgFn ...func(*config.Config)) *TestEnv {
	t.Helper()

	pool := testdb.Setup(t)

	if len(cfgFn) == 0 {
		defaultHarnessOnce.Do(func() {
			defaultHarness, defaultHarnessErr = buildHarness(context.Background(), pool, defaultConfig())
		})
		if defaultHarnessErr != nil {
			t.Fatalf("failed to build default test harness: %v", defaultHarnessErr)
		}

		mailRecorder := mailertest.NewRecordingTransport("")
		destRecorder := &DestinationRecorder{}
		defaultHarness.mail.set(mailRecorder)
		defaultHarness.destinations.set(destRecorder)
		defaultHarness.state.Reset()
		defaultHarness.dns.Reset()
		defaultHarness.credentials.ResetLockout()
		defaultHarness.resetLimit()

		cfgCopy := *defaultHarness.cfg
		return &TestEnv{
			Pool:         defaultHarness.pool,
			Queries:      defaultHarness.queries,
			Handler:      defaultHarness.handler,
			Server:       defaultHarness.server,
			Cfg:          &cfgCopy,
			Mail:         mailRecorder,
			Destinations: destRecorder,
			DNS:          defaultHarness.dns,
		}
	}

	cfg := defaultConfig()
	for _, fn := range cfgFn {
		fn(cfg)
	}

	h, err := buildHarness(t.Context(), pool, cfg)
	if err != nil {
		t.Fatalf("failed to build custom test harness: %v", err)
	}
	t.Cleanup(h.server.Close)

	mailRecorder := mailertest.NewRecordingTransport("")
	destRecorder := &DestinationRecorder{}
	h.mail.set(mailRecorder)
	h.destinations.set(destRecorder)

	return &TestEnv{
		Pool:         h.pool,
		Queries:      h.queries,
		Handler:      h.handler,
		Server:       h.server,
		Cfg:          cfg,
		Mail:         mailRecorder,
		Destinations: destRecorder,
		DNS:          h.dns,
	}
}

// SeedUser creates a test user and session, returning the session token.
func (e *TestEnv) SeedUser(t *testing.T, id, name, email, role string) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now()

	_, err := e.Pool.Exec(ctx, `
		INSERT INTO "user" (id, name, email, email_verified, created_at, updated_at, role, notifications)
		VALUES ($1, $2, $3, true, $4, $4, $5, '[]'::jsonb)
	`, id, name, email, now, role)
	if err != nil {
		t.Fatalf("failed to seed user: %v", err)
	}

	token := fmt.Sprintf("test-token-%s", id)
	_, err = e.Pool.Exec(ctx, `
		INSERT INTO session (id, expires_at, token, created_at, updated_at, user_id)
		VALUES ($1, $2, $3, $4, $4, $5)
	`, fmt.Sprintf("session-%s", id), now.Add(24*time.Hour), access.HashSessionToken(token), now, id)
	if err != nil {
		t.Fatalf("failed to seed session: %v", err)
	}

	return token
}

// SeedOrganization creates a test organization and adds the user as a member.
func (e *TestEnv) SeedOrganization(t *testing.T, orgID, name, slug, userID string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()

	_, err := e.Pool.Exec(ctx, `
		INSERT INTO organization (id, name, slug, created_at)
		VALUES ($1, $2, $3, $4)
	`, orgID, name, slug, now)
	if err != nil {
		t.Fatalf("failed to seed organization: %v", err)
	}

	_, err = e.Pool.Exec(ctx, `
		INSERT INTO member (id, organization_id, user_id, role, created_at)
		VALUES ($1, $2, $3, 'owner', $4)
	`, fmt.Sprintf("member-%s-%s", orgID, userID), orgID, userID, now)
	if err != nil {
		t.Fatalf("failed to seed member: %v", err)
	}

	// Set as active organization on the user's session
	_, err = e.Pool.Exec(ctx, `
		UPDATE session SET active_organization_id = $1 WHERE user_id = $2 AND active_organization_id IS NULL
	`, orgID, userID)
	if err != nil {
		t.Fatalf("failed to set active organization: %v", err)
	}
}

// SeedMember adds a user to an existing organization with an explicit role.
// SeedOrganization always creates an owner, so this is what makes role-gated
// behaviour (member vs owner/admin) testable.
func (e *TestEnv) SeedMember(t *testing.T, orgID, userID, role string) {
	t.Helper()
	ctx := context.Background()

	_, err := e.Pool.Exec(ctx, `
		INSERT INTO member (id, organization_id, user_id, role, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`, fmt.Sprintf("member-%s-%s", orgID, userID), orgID, userID, role, time.Now())
	if err != nil {
		t.Fatalf("failed to seed member: %v", err)
	}

	_, err = e.Pool.Exec(ctx, `
		UPDATE session SET active_organization_id = $1 WHERE user_id = $2 AND active_organization_id IS NULL
	`, orgID, userID)
	if err != nil {
		t.Fatalf("failed to set active organization: %v", err)
	}
}

// SeedShop creates a test shop in an organization.
func (e *TestEnv) SeedShop(t *testing.T, orgID, name string) int {
	t.Helper()
	ctx := context.Background()
	now := time.Now()

	var id int
	err := e.Pool.QueryRow(ctx, `
		INSERT INTO shop (organization_id, name, created_at, updated_at)
		VALUES ($1, $2, $3, $3)
		RETURNING id
	`, orgID, name, now).Scan(&id)
	if err != nil {
		t.Fatalf("failed to seed shop: %v", err)
	}
	return id
}

// SeedEnvironment creates a test environment in an organization/shop.
// It also sets the environment as the shop's default if none is set.
func (e *TestEnv) SeedEnvironment(t *testing.T, orgID string, shopID int, name, url string) int {
	t.Helper()
	ctx := context.Background()
	now := time.Now()

	var id int
	err := e.Pool.QueryRow(ctx, `
		INSERT INTO environment (organization_id, shop_id, name, url, client_id, client_secret, shopware_version, environment_token, created_at)
		VALUES ($1, $2, $3, $4, 'test-client', 'test-secret', '6.5.0.0', 'test-environment-token', $5)
		RETURNING id
	`, orgID, shopID, name, url, now).Scan(&id)
	if err != nil {
		t.Fatalf("failed to seed environment: %v", err)
	}

	// Auto-set as shop default if not yet set
	_, _ = e.Pool.Exec(ctx, `
		UPDATE shop SET default_environment_id = $1 WHERE id = $2 AND default_environment_id IS NULL
	`, id, shopID)

	return id
}

// SeedNotification creates a test notification for a user.
func (e *TestEnv) SeedNotification(t *testing.T, userID, key, level, title, message string) int {
	t.Helper()
	ctx := context.Background()
	now := time.Now()

	var id int
	err := e.Pool.QueryRow(ctx, `
		INSERT INTO user_notification (user_id, key, level, title, message, link, read, created_at)
		VALUES ($1, $2, $3, $4, $5, '{"url":"http://example.com","label":"View"}'::jsonb, false, $6)
		RETURNING id
	`, userID, key, level, title, message, now).Scan(&id)
	if err != nil {
		t.Fatalf("failed to seed notification: %v", err)
	}
	return id
}

// NewMockShopwareServer creates a mock Shopware API server that handles OAuth token and info endpoints.
func NewMockShopwareServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/api/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"mock-token","expires_in":600}`))
	})

	mux.HandleFunc("/api/_info/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"6.5.0.0"}`))
	})

	return httptest.NewServer(mux)
}

// noopTransport is an in-memory goqueue.Transport that accepts sends and never
// delivers. It lets handlers dispatch jobs in tests without a real broker.
type noopTransport struct{}

func (noopTransport) Send(context.Context, *goqueue.Envelope) error { return nil }
func (noopTransport) Receive(context.Context) (<-chan *goqueue.Envelope, error) {
	ch := make(chan *goqueue.Envelope)
	close(ch)
	return ch, nil
}
func (noopTransport) Ack(context.Context, *goqueue.Envelope) error        { return nil }
func (noopTransport) Nack(context.Context, *goqueue.Envelope, bool) error { return nil }
func (noopTransport) Retry(context.Context, *goqueue.Envelope) error      { return nil }

// Get performs a context-aware GET, replacing http.Get in tests so requests
// carry the test's context (and satisfy the noctx linter).
func Get(t *testing.T, url string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return http.DefaultClient.Do(req)
}

// Post performs a context-aware POST, replacing http.Post in tests.
func Post(t *testing.T, url, contentType string, body io.Reader) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	return http.DefaultClient.Do(req)
}

// NewRequest builds a context-aware request, replacing http.NewRequest in tests.
func NewRequest(t *testing.T, method, url string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, body)
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}
	return req
}

// AuthRequest creates a new HTTP request with the session token set.
func (e *TestEnv) AuthRequest(t *testing.T, method, path, token string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, e.Server.URL+path, nil)
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}
