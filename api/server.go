package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/apirouter"
	"github.com/friendsofshopware/shopmon/api/internal/audit"
	auditpostgres "github.com/friendsofshopware/shopmon/api/internal/audit/postgres"
	"github.com/friendsofshopware/shopmon/api/internal/auth"
	"github.com/friendsofshopware/shopmon/api/internal/catalog"
	catalogadvisory "github.com/friendsofshopware/shopmon/api/internal/catalog/advisory"
	catalogpostgres "github.com/friendsofshopware/shopmon/api/internal/catalog/postgres"
	catalogshopware "github.com/friendsofshopware/shopmon/api/internal/catalog/shopware"
	"github.com/friendsofshopware/shopmon/api/internal/config"
	"github.com/friendsofshopware/shopmon/api/internal/dashboard"
	dashboardpostgres "github.com/friendsofshopware/shopmon/api/internal/dashboard/postgres"
	"github.com/friendsofshopware/shopmon/api/internal/database"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/delivery"
	"github.com/friendsofshopware/shopmon/api/internal/deployment"
	deploymentpostgres "github.com/friendsofshopware/shopmon/api/internal/deployment/postgres"
	deploymentqueue "github.com/friendsofshopware/shopmon/api/internal/deployment/queue"
	deployments3 "github.com/friendsofshopware/shopmon/api/internal/deployment/s3output"
	"github.com/friendsofshopware/shopmon/api/internal/handler"
	"github.com/friendsofshopware/shopmon/api/internal/httputil"
	"github.com/friendsofshopware/shopmon/api/internal/identity"
	credentialmail "github.com/friendsofshopware/shopmon/api/internal/identity/credentialmail"
	identitypasskey "github.com/friendsofshopware/shopmon/api/internal/identity/passkey"
	passkeypostgres "github.com/friendsofshopware/shopmon/api/internal/identity/passkey/postgres"
	identitypostgres "github.com/friendsofshopware/shopmon/api/internal/identity/postgres"
	"github.com/friendsofshopware/shopmon/api/internal/identity/redisstate"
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
	"github.com/friendsofshopware/shopmon/api/internal/storage"
	"github.com/friendsofshopware/shopmon/api/internal/suppression"
	suppressionpostgres "github.com/friendsofshopware/shopmon/api/internal/suppression/postgres"
	"github.com/friendsofshopware/shopmon/api/internal/telemetry"
	"github.com/friendsofshopware/shopmon/api/internal/webui"
	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/spf13/cobra"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

func serverCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "server",
		Short: "Start the HTTP API server",
		RunE:  runServer,
	}
}

func runServer(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	shopware.AllowPrivateNetworks(cfg.AllowPrivateShopURLs)

	ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// OpenTelemetry — API reports as ${OTEL_SERVICE_NAME}-api (worker appends -worker).
	otelShutdown := telemetry.Setup(ctx, telemetryConfig(cfg, cfg.OtelServiceName+"-api"))
	defer func() {
		if err := otelShutdown(context.Background()); err != nil {
			slog.Error("otel shutdown error", "error", err)
		}
	}()

	// Database
	pool, err := database.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	q := queries.New(pool)

	// S3 Storage
	var s3 *storage.S3Storage
	if cfg.S3Endpoint != "" {
		s3, err = storage.NewS3Storage(cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3Bucket, cfg.S3Region)
		if err != nil {
			return err
		}
	}

	// Mail
	mailSvc, err := mail.NewService(mail.Config{
		DSN:         cfg.MailDSN,
		From:        cfg.MailFrom,
		ReplyTo:     cfg.SMTPReplyTo,
		FrontendURL: cfg.FrontendURL,
	})
	if err != nil {
		return err
	}
	defer func() { _ = mailSvc.Close() }()

	// Dispatch-only queue bus. Executable handlers are registered exclusively by
	// the worker process.
	bus, closeBus, err := jobs.NewBus(ctx, pool, busConfig(cfg))
	if err != nil {
		return err
	}
	defer func() { _ = closeBus() }()

	organizationRepository := organizationpostgres.NewAuthorizationRepository(q)
	organizationAuthorizer := organization.NewAuthorizer(organizationRepository)
	organizationStore := organizationpostgres.NewRepository(pool, q)
	organizationMailer := organizationmail.New(mailSvc, cfg.FrontendURL)
	organizationService := organization.NewService(organizationStore, organizationAuthorizer, organizationMailer)
	monitoringRepository := monitoringpostgres.NewRepository(pool, q)
	monitoringGateway := monitoringshopware.NewGateway(cfg.AppSecret)
	monitoringDispatcher := monitoringqueue.NewDispatcher(bus)
	var monitoringOutputs monitoring.DeploymentOutputStore
	if s3 != nil {
		monitoringOutputs = s3
	}
	monitoringService := monitoring.NewService(monitoringRepository, organizationAuthorizer, monitoringGateway, monitoringDispatcher, monitoringOutputs)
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
	var deploymentOutputs deployment.OutputStore
	if s3 != nil {
		deploymentOutputs = deployments3.NewStore(s3)
	}
	deploymentService := deployment.NewService(deploymentRepository, organizationAuthorizer, deploymentOutputs, deploymentDispatcher, cfg.FrontendURL, cfg.DeploymentScrapeDelay)
	catalogRepository := catalogpostgres.NewVersionRepository(q)
	catalogGateway := catalogshopware.NewGateway(shopwareaccount.NewClient(cfg.ShopwareAPIURL, httputil.NewHTTPClient(httputil.WithTimeout(30*time.Second))))
	catalogService := catalog.NewService(catalogRepository, catalogGateway)
	accountReadModel := accountread.NewService(q)
	adminReadModel := adminread.NewService(q)
	advisoryReadModel := advisoryread.NewService(pool, q, catalogadvisory.NewGHSAFetcher(cfg.GithubToken))
	suppressionService := suppression.NewService(suppressionpostgres.NewRepository(pool, q), organizationAuthorizer)
	environmentReadModel := environmentread.NewService(q, organizationAuthorizer, cfg)
	jobDispatcher := jobs.NewDispatcher(bus)
	ssoRepository := ssopostgres.NewRepository(q)
	ssoGateway := ssooidc.NewGateway(15 * time.Second)
	ssoService := organizationsso.NewService(ssoRepository, organizationAuthorizer, ssoGateway, net.DefaultResolver)
	destinationService := destination.NewService(destinationpostgres.NewRepository(q), organizationAuthorizer, delivery.NewClient(10*time.Second), cfg.AppSecret)
	identityAccountRepository := identitypostgres.NewAccountRepository(q)
	identityAccountService := identity.NewAccountService(identityAccountRepository)
	identityAdminRepository := identitypostgres.NewAdminRepository(pool, q)
	identityAdminService := identity.NewAdminService(identityAdminRepository)
	sessionLifecycleRepository := identitypostgres.NewSessionLifecycleRepository(q)
	sessionService := identity.NewSessionService(sessionLifecycleRepository)
	credentialRepository := identitypostgres.NewCredentialRepository(pool, q)
	credentialMailer := credentialmail.New(mailSvc, cfg.FrontendURL)
	credentialService := identity.NewCredentialService(credentialRepository, sessionService, credentialMailer, identity.CredentialConfig{
		RegistrationEnabled: !cfg.DisableRegistration,
	})
	federatedRepository := identitypostgres.NewFederatedRepository(pool, q)
	federatedService := identity.NewFederatedService(federatedRepository)
	challengeStore, err := redisstate.New(cfg.RedisURL, "shopmon:challenge:")
	if err != nil {
		return err
	}
	defer func() {
		if err := challengeStore.Close(); err != nil {
			slog.Error("failed to close identity state store", "error", err)
		}
	}()
	passkeyRepository := passkeypostgres.NewRepository(q)
	passkeyService, err := identitypasskey.NewService(identitypasskey.Config{
		RPID: cfg.WebAuthnRPID, RPName: cfg.WebAuthnRPName, RPOrigins: cfg.WebAuthnRPOrigins,
	}, passkeyRepository, challengeStore, sessionService, credentialMailer)
	if err != nil {
		return err
	}
	auditRepository := auditpostgres.NewRepository(q)
	auditService := audit.NewService(auditRepository)

	// Handler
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
		Destinations:  destinationService,
		Dashboards:    dashboard.NewService(dashboardpostgres.NewRepository(pool, q), organizationAuthorizer),
		Account:       accountReadModel,
		Admin:         adminReadModel,
		Environments:  environmentReadModel,
		Advisories:    advisoryReadModel,
		Suppressions:  suppressionService,
		AdvisorySync:  jobDispatcher,
	})

	// Router
	r := chi.NewRouter()
	if cfg.OtelEnabled {
		r.Use(func(next http.Handler) http.Handler {
			return otelhttp.NewMiddleware("",
				// Only trace API/auth traffic. Everything else is served by the
				// embedded frontend handler (static assets + SPA fallback), which
				// would otherwise create a high-cardinality span per asset URL.
				otelhttp.WithFilter(func(r *http.Request) bool {
					return r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/")
				}),
			)(next)
		})
		// Must run after otelhttp so it can decorate the span, but the route
		// pattern is only known once chi has matched (i.e. after next returns).
		r.Use(middleware.RouteTag)
	}
	r.Use(middleware.Logger)
	// Use our own recoverer so panics on API routes return the standard JSON
	// error shape instead of chi's plain-text 500.
	r.Use(middleware.Recoverer)
	if len(cfg.TrustedProxies) > 0 {
		r.Use(chimiddleware.ClientIPFromXFF(cfg.TrustedProxies...))
	} else {
		r.Use(chimiddleware.ClientIPFromRemoteAddr)
	}
	r.Use(middleware.TraceIDHeader)

	// Auth handler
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
		State:         challengeStore,
		Config: auth.HandlerConfig{
			FrontendURL:        cfg.FrontendURL,
			GitHubClientID:     cfg.GithubClientID,
			GitHubClientSecret: cfg.GithubClientSecret,
		},
	})
	sessionRepository := identitypostgres.NewSessionRepository(q)
	sessionAuthenticator := identity.NewSessionAuthenticator(sessionRepository)

	// API routes
	r.Route("/api", func(apiRouter chi.Router) {
		apiRouter.Use(middleware.OptionalAuthMiddleware(sessionAuthenticator))

		// Register Huma operations with consistent JSON error handling. The
		// wiring lives in internal/apirouter so the production server and the
		// test harness share one source of truth.
		//
		// RequireAuth is intentionally NOT applied to the API routes: this
		// sub-router also serves intentionally public endpoints
		// (/api/openapi.yaml, /api/docs, the auth routes and health), so a
		// blanket guard would break them. OptionalAuthMiddleware above populates
		// the user context, and each handler enforces auth via h.requireUser.
		apirouter.Mount(apiRouter, h, authHandler, apirouter.Options{
			AuthRateLimit: auth.RateLimitMiddleware(auth.NewRateLimiter(ctx, 60*time.Second, cfg.AuthRateLimitMax)),
		})
	})

	if frontendHandler, ok := webui.Handler(); ok {
		slog.Info("serving embedded frontend")
		r.NotFound(frontendHandler.ServeHTTP)
	} else {
		slog.Warn("no embedded frontend assets were found")
	}

	// Wrap router so /healthz bypasses all middleware (tracing, logging, etc.)
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		r.ServeHTTP(w, req)
	})

	srv := newHTTPServer(cfg.ListenAddr, handler)

	serverErr := make(chan error, 1)
	go func() {
		slog.Info("starting server", "addr", cfg.ListenAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
	}

	slog.Info("shutting down server...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	return srv.Shutdown(shutdownCtx)
}

// newHTTPServer bounds how long a client may take to send a request and how
// long idle keep-alive connections stay open, so slow or stalled clients
// cannot hold connections indefinitely. WriteTimeout is generous because
// some API calls wait on shops or the Shopware account API.
func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}
