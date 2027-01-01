package monitoring

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/monitoring/sitespeed"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/uptime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubRepository struct {
	uptimeInterval         *int
	uptimeDefault          time.Duration
	uptimeIntervalCalls    int
	upcomingMaintenance    int
	createdMaintenance     []uptime.Maintenance
	deleteMaintenanceErr   error
	shop                   Shop
	shopErr                error
	environment            Environment
	environmentErr         error
	createShopResult       CreateShopResult
	createShopErr          error
	createEnvironmentID    int32
	createEnvironmentErr   error
	createdShop            CreateShopRecord
	createdEnvironment     CreateEnvironmentRecord
	updatedShop            Shop
	updatedDefaultID       *int32
	updateShopCalls        int
	shopEnvironmentCount   int32
	countErr               error
	deleteShopCalls        int
	deleteShopErr          error
	updatedEnvironment     Environment
	updateEnvironmentCalls int
	updateEnvironmentErr   error

	acknowledgedEvent       int64
	acknowledgedRevision    int32
	acknowledgedBy          string
	acknowledgedNote        *string
	acknowledgedEnvironment int32
	acknowledgeErr          error
	acknowledgedBatch       []ReviewedAccountEvent
	acknowledgedCount       int

	accountMonitoringEnvironment int32
	accountMonitoringEnabled     bool
	accountMonitoringCalls       int
	accountMonitoringErr         error

	deleteEnvironmentCalls int
	deleteEnvironmentErr   error
	deploymentIDs          []int32
	deploymentIDsErr       error
	sitespeedCalls         int
	sitespeedEnabled       bool
	sitespeedURLs          []string
	sitespeedErr           error
}

func (r *stubRepository) FindShop(context.Context, int32) (Shop, error) {
	return r.shop, r.shopErr
}

func (r *stubRepository) FindEnvironment(context.Context, int32) (Environment, error) {
	return r.environment, r.environmentErr
}

func (r *stubRepository) CreateShopWithEnvironment(_ context.Context, shop CreateShopRecord, environment CreateEnvironmentRecord) (int32, int32, error) {
	r.createdShop = shop
	r.createdEnvironment = environment
	return r.createShopResult.ShopID, r.createShopResult.EnvironmentID, r.createShopErr
}

func (r *stubRepository) CreateEnvironment(_ context.Context, environment CreateEnvironmentRecord) (int32, error) {
	r.createdEnvironment = environment
	return r.createEnvironmentID, r.createEnvironmentErr
}

func (r *stubRepository) UpdateShop(_ context.Context, shop Shop, defaultEnvironmentID *int32) error {
	r.updateShopCalls++
	r.updatedShop = shop
	r.updatedDefaultID = defaultEnvironmentID
	return nil
}

func (r *stubRepository) CountShopEnvironments(context.Context, int32) (int32, error) {
	return r.shopEnvironmentCount, r.countErr
}

func (r *stubRepository) DeleteShop(context.Context, int32, string) error {
	r.deleteShopCalls++
	return r.deleteShopErr
}

func (r *stubRepository) UpdateEnvironment(_ context.Context, environment Environment) error {
	r.updateEnvironmentCalls++
	r.updatedEnvironment = environment
	return r.updateEnvironmentErr
}

func (r *stubRepository) DeleteEnvironment(context.Context, int32) error {
	r.deleteEnvironmentCalls++
	return r.deleteEnvironmentErr
}

func (r *stubRepository) ListDeploymentIDs(context.Context, int32) ([]int32, error) {
	return r.deploymentIDs, r.deploymentIDsErr
}

func (r *stubRepository) SetUptimeInterval(_ context.Context, _ int32, seconds *int, defaultInterval time.Duration, _ time.Time) error {
	r.uptimeIntervalCalls++
	r.uptimeInterval = seconds
	r.uptimeDefault = defaultInterval
	return nil
}

func (r *stubRepository) CountUpcomingUptimeMaintenance(context.Context, int32, time.Time) (int, error) {
	return r.upcomingMaintenance, nil
}

func (r *stubRepository) CreateUptimeMaintenance(_ context.Context, _ int32, window uptime.Maintenance, _ string) (int32, error) {
	r.createdMaintenance = append(r.createdMaintenance, window)
	return int32(len(r.createdMaintenance)), nil //nolint:gosec // test
}

func (r *stubRepository) DeleteUptimeMaintenance(context.Context, int32, int32) error {
	return r.deleteMaintenanceErr
}

func (r *stubRepository) UpdateSitespeedSettings(_ context.Context, _ int32, enabled bool, urls []string) error {
	r.sitespeedCalls++
	r.sitespeedEnabled = enabled
	r.sitespeedURLs = urls
	return r.sitespeedErr
}

func (r *stubRepository) SubscribeEnvironment(context.Context, string, int32) error {
	return nil
}

func (r *stubRepository) UnsubscribeEnvironment(context.Context, string, int32) error {
	return nil
}

func (r *stubRepository) IsEnvironmentSubscribed(context.Context, string, int32) (bool, error) {
	return false, nil
}

func (r *stubRepository) AcknowledgeAccountEvent(_ context.Context, environmentID int32, eventID int64, revision int32, userID string, note *string) error {
	r.acknowledgedEvent = eventID
	r.acknowledgedRevision = revision
	r.acknowledgedBy = userID
	r.acknowledgedNote = note
	r.acknowledgedEnvironment = environmentID
	return r.acknowledgeErr
}

func (r *stubRepository) AcknowledgeAccountEvents(_ context.Context, environmentID int32, events []ReviewedAccountEvent, userID string, note *string) (int, error) {
	r.acknowledgedBatch = events
	r.acknowledgedBy = userID
	r.acknowledgedNote = note
	r.acknowledgedEnvironment = environmentID
	return r.acknowledgedCount, r.acknowledgeErr
}

func (r *stubRepository) SetAccountMonitoring(_ context.Context, environmentID int32, enabled bool, _ string) error {
	r.accountMonitoringEnvironment = environmentID
	r.accountMonitoringEnabled = enabled
	r.accountMonitoringCalls++
	return r.accountMonitoringErr
}

type stubAuthorizer struct {
	member bool
	// plainMember makes a member without the owner or admin role.
	plainMember bool
	err         error
	calls       int
}

func (a *stubAuthorizer) CanManage(context.Context, string, string) (bool, error) {
	return a.member && !a.plainMember, a.err
}

func (a *stubAuthorizer) IsMember(context.Context, string, string) (bool, error) {
	a.calls++
	return a.member, a.err
}

type stubEnvironmentGateway struct {
	shopInfo        ShopInfo
	validateErr     error
	validateCalls   int
	credentials     ConnectionCredentials
	encryptedSecret string
	encryptErr      error
	clearErr        error
	rescheduleErr   error
	logCalls        int
}

func (g *stubEnvironmentGateway) ValidateConnection(_ context.Context, credentials ConnectionCredentials) (ShopInfo, error) {
	g.validateCalls++
	g.credentials = credentials
	return g.shopInfo, g.validateErr
}

func (g *stubEnvironmentGateway) EncryptSecret(string) (string, error) {
	return g.encryptedSecret, g.encryptErr
}

func (g *stubEnvironmentGateway) ClearCache(context.Context, StoredCredentials) error {
	return g.clearErr
}

func (g *stubEnvironmentGateway) RescheduleTask(context.Context, StoredCredentials, string, time.Time) error {
	return g.rescheduleErr
}

func (g *stubEnvironmentGateway) LogFiles(context.Context, StoredCredentials) ([]string, error) {
	g.logCalls++
	return []string{"prod.log"}, nil
}

func (g *stubEnvironmentGateway) LogEntries(context.Context, StoredCredentials, string, int, int) (LogPage, error) {
	g.logCalls++
	return LogPage{}, nil
}

type stubJobDispatcher struct {
	scrapeIDs    []int32
	scrapeCtx    context.Context
	sitespeedIDs []int32
	scrapeErr    error
	sitespeedErr error
}

func (d *stubJobDispatcher) DispatchEnvironmentScrape(ctx context.Context, environmentID int32) error {
	d.scrapeCtx = ctx
	d.scrapeIDs = append(d.scrapeIDs, environmentID)
	return d.scrapeErr
}

func (d *stubJobDispatcher) DispatchSitespeedScrape(_ context.Context, environmentID int32) error {
	d.sitespeedIDs = append(d.sitespeedIDs, environmentID)
	return d.sitespeedErr
}

func TestCreateShopOrchestratesLifecycle(t *testing.T) {
	repository := &stubRepository{createShopResult: CreateShopResult{ShopID: 10, EnvironmentID: 20}}
	authorizer := &stubAuthorizer{member: true}
	gateway := &stubEnvironmentGateway{shopInfo: ShopInfo{Version: "6.7.0"}, encryptedSecret: "encrypted"}
	jobs := &stubJobDispatcher{}
	service := NewService(repository, authorizer, gateway, jobs, nil)

	result, err := service.CreateShop(t.Context(), CreateShopCommand{
		UserID:          "user-1",
		OrganizationID:  "org-1",
		Name:            "Shop",
		EnvironmentName: "Production",
		EnvironmentURL:  "https://shop.example.com",
		ClientID:        "client",
		ClientSecret:    "secret",
	})

	require.NoError(t, err)
	assert.Equal(t, CreateShopResult{ShopID: 10, EnvironmentID: 20}, result)
	assert.Equal(t, "org-1", repository.createdShop.OrganizationID)
	assert.Equal(t, "encrypted", repository.createdEnvironment.EncryptedClientSecret)
	assert.Equal(t, "6.7.0", repository.createdEnvironment.ShopwareVersion)
	assert.Equal(t, []int32{20}, jobs.scrapeIDs)
}

func TestCreateShopStopsBeforeSideEffectsWhenUnauthorized(t *testing.T) {
	repository := &stubRepository{}
	authorizer := &stubAuthorizer{}
	gateway := &stubEnvironmentGateway{}
	service := NewService(repository, authorizer, gateway, &stubJobDispatcher{}, nil)

	_, err := service.CreateShop(t.Context(), CreateShopCommand{UserID: "user-1", OrganizationID: "org-1"})

	require.ErrorIs(t, err, ErrNotAuthorized)
	assert.Equal(t, 0, gateway.validateCalls)
	assert.Empty(t, repository.createdShop.OrganizationID)
}

func TestCreationEnvironmentTokens(t *testing.T) {
	for _, createShop := range []bool{true, false} {
		for _, token := range []string{"", "client-generated-token"} {
			t.Run(fmt.Sprintf("shop=%t/provided=%t", createShop, token != ""), func(t *testing.T) {
				repository := &stubRepository{shop: Shop{OrganizationID: "org-1"}}
				gateway := &stubEnvironmentGateway{}
				service := NewService(repository, &stubAuthorizer{member: true}, gateway, &stubJobDispatcher{}, nil)

				if createShop {
					_, err := service.CreateShop(t.Context(), CreateShopCommand{OrganizationID: "org-1", EnvironmentToken: token})
					require.NoError(t, err)
				} else {
					_, err := service.CreateEnvironment(t.Context(), CreateEnvironmentCommand{EnvironmentToken: token})
					require.NoError(t, err)
				}

				storedToken := repository.createdEnvironment.EnvironmentToken
				if token == "" {
					assert.Regexp(t, `^[0-9a-f]{64}$`, storedToken)
				} else {
					assert.Equal(t, token, storedToken)
				}
				assert.Equal(t, storedToken, gateway.credentials.EnvironmentToken)
			})
		}
	}
}

func TestUpdateShopValidatesDefaultEnvironmentBeforeWriting(t *testing.T) {
	defaultID := int32(22)
	repository := &stubRepository{
		shop:        Shop{ID: 10, OrganizationID: "org-1", Name: "Shop"},
		environment: Environment{ID: defaultID, ShopID: 99, OrganizationID: "org-1"},
	}
	service := NewService(repository, &stubAuthorizer{member: true}, &stubEnvironmentGateway{}, &stubJobDispatcher{}, nil)

	err := service.UpdateShop(t.Context(), UpdateShopCommand{
		UserID:               "user-1",
		OrganizationID:       "org-1",
		ShopID:               10,
		DefaultEnvironmentID: &defaultID,
	})

	require.ErrorIs(t, err, ErrDefaultEnvironmentMismatch)
	assert.Equal(t, 0, repository.updateShopCalls)
}

func TestUpdateEnvironmentValidatesAndEncryptsNewSecret(t *testing.T) {
	repository := &stubRepository{environment: Environment{
		ID:                    20,
		OrganizationID:        "org-1",
		ShopID:                10,
		URL:                   "https://old.example.com",
		ClientID:              "old-client",
		EncryptedClientSecret: "old-encrypted",
	}}
	gateway := &stubEnvironmentGateway{encryptedSecret: "new-encrypted"}
	service := NewService(repository, &stubAuthorizer{member: true}, gateway, &stubJobDispatcher{}, nil)
	url := "https://new.example.com"
	clientID := "new-client"
	secret := "new-secret"

	err := service.UpdateEnvironment(t.Context(), UpdateEnvironmentCommand{
		UserID:        "user-1",
		EnvironmentID: 20,
		ShopID:        10,
		URL:           &url,
		ClientID:      &clientID,
		ClientSecret:  &secret,
	})

	require.NoError(t, err)
	assert.Equal(t, ConnectionCredentials{URL: url, ClientID: clientID, ClientSecret: secret}, gateway.credentials)
	assert.Equal(t, "new-encrypted", repository.updatedEnvironment.EncryptedClientSecret)
	assert.Equal(t, 1, repository.updateEnvironmentCalls)
}

func TestUpdateEnvironmentRequiresSecretForNewTarget(t *testing.T) {
	newURL := "https://attacker.example.com"
	sameURL := "https://old.example.com/"
	newClientID := "other-client"
	sameClientID := "old-client"
	empty := ""

	cases := map[string]UpdateEnvironmentCommand{
		"new URL":               {URL: &newURL},
		"new client ID":         {ClientID: &newClientID},
		"new URL, empty secret": {URL: &newURL, ClientSecret: &empty},
		"new client ID and URL": {URL: &newURL, ClientID: &newClientID},
	}
	for name, cmd := range cases {
		t.Run(name, func(t *testing.T) {
			repository := &stubRepository{environment: Environment{
				ID: 20, OrganizationID: "org-1", ShopID: 10,
				URL: "https://old.example.com", ClientID: "old-client", EncryptedClientSecret: "old-encrypted",
			}}
			gateway := &stubEnvironmentGateway{}
			service := NewService(repository, &stubAuthorizer{member: true}, gateway, &stubJobDispatcher{}, nil)
			cmd.UserID, cmd.EnvironmentID, cmd.ShopID = "user-1", 20, 10

			err := service.UpdateEnvironment(t.Context(), cmd)

			require.ErrorIs(t, err, ErrClientSecretRequired)
			assert.Equal(t, 0, repository.updateEnvironmentCalls)
			assert.Equal(t, ConnectionCredentials{}, gateway.credentials, "no connection may be attempted")
		})
	}

	t.Run("unchanged target keeps stored secret", func(t *testing.T) {
		repository := &stubRepository{environment: Environment{
			ID: 20, OrganizationID: "org-1", ShopID: 10,
			URL: "https://old.example.com", ClientID: "old-client", EncryptedClientSecret: "old-encrypted",
		}}
		service := NewService(repository, &stubAuthorizer{member: true}, &stubEnvironmentGateway{}, &stubJobDispatcher{}, nil)
		name := "Renamed"

		err := service.UpdateEnvironment(t.Context(), UpdateEnvironmentCommand{
			UserID: "user-1", EnvironmentID: 20, ShopID: 10,
			Name: &name, URL: &sameURL, ClientID: &sameClientID,
		})

		require.NoError(t, err)
		assert.Equal(t, "old-encrypted", repository.updatedEnvironment.EncryptedClientSecret)
		assert.Equal(t, 1, repository.updateEnvironmentCalls)
	})
}

func TestDeleteShopRejectsExistingEnvironments(t *testing.T) {
	repository := &stubRepository{
		shop:                 Shop{ID: 10, OrganizationID: "org-1"},
		shopEnvironmentCount: 1,
	}
	service := NewService(repository, &stubAuthorizer{member: true}, &stubEnvironmentGateway{}, &stubJobDispatcher{}, nil)

	err := service.DeleteShop(t.Context(), "user-1", "org-1", 10)

	require.ErrorIs(t, err, ErrShopHasEnvironments)
	assert.Equal(t, 0, repository.deleteShopCalls)
}

func TestRefreshEnvironmentDispatchesRequestedJobs(t *testing.T) {
	repository := &stubRepository{environment: Environment{ID: 20, OrganizationID: "org-1"}}
	jobs := &stubJobDispatcher{}
	service := NewService(repository, &stubAuthorizer{member: true}, &stubEnvironmentGateway{}, jobs, nil)

	err := service.RefreshEnvironment(t.Context(), "user-1", 20, true)

	require.NoError(t, err)
	assert.Equal(t, []int32{20}, jobs.scrapeIDs)
	assert.Equal(t, []int32{20}, jobs.sitespeedIDs)
}

func TestRefreshEnvironmentReturnsMandatoryDispatchError(t *testing.T) {
	dispatchErr := errors.New("queue unavailable")
	repository := &stubRepository{environment: Environment{ID: 20, OrganizationID: "org-1"}}
	jobs := &stubJobDispatcher{scrapeErr: dispatchErr}
	service := NewService(repository, &stubAuthorizer{member: true}, &stubEnvironmentGateway{}, jobs, nil)

	err := service.RefreshEnvironment(t.Context(), "user-1", 20, true)

	require.ErrorIs(t, err, dispatchErr)
	assert.Empty(t, jobs.sitespeedIDs)
}

func TestSitespeedURLValidationPrecedesPersistence(t *testing.T) {
	for _, value := range []string{"", " ", "ftp://example.com", "https://user:secret@example.com"} {
		repository := &stubRepository{environment: Environment{ID: 1, OrganizationID: "org"}}
		service := NewService(repository, &stubAuthorizer{member: true}, &stubEnvironmentGateway{}, &stubJobDispatcher{}, nil)
		require.Error(t, service.UpdateSitespeedSettings(t.Context(), "user", 1, true, []string{value}))
		assert.Zero(t, repository.sitespeedCalls)
	}
	repository := &stubRepository{environment: Environment{ID: 1, OrganizationID: "org", URL: "https://example.com"}}
	service := NewService(repository, &stubAuthorizer{member: true}, &stubEnvironmentGateway{}, &stubJobDispatcher{}, nil)
	require.NoError(t, service.UpdateSitespeedSettings(t.Context(), "user", 1, true, []string{" https://example.com "}))
	assert.Equal(t, []string{"https://example.com"}, repository.sitespeedURLs)
}

func TestUpdateSitespeedSettingsKeepsURLsOnTheShopDomain(t *testing.T) {
	repository := &stubRepository{environment: Environment{ID: 20, OrganizationID: "org-1", URL: "https://www.shop.de"}}
	service := NewService(repository, &stubAuthorizer{member: true}, &stubEnvironmentGateway{}, &stubJobDispatcher{}, nil)

	err := service.UpdateSitespeedSettings(t.Context(), "user-1", 20, true, []string{"https://shop.de/a", "https://attacker.example.com/"})
	require.ErrorIs(t, err, sitespeed.ErrURLOutsideShop)
	assert.Equal(t, 0, repository.sitespeedCalls)

	require.NoError(t, service.UpdateSitespeedSettings(t.Context(), "user-1", 20, true, []string{"https://shop.de/a", "https://www.shop.de/b"}))
	assert.Equal(t, []string{"https://shop.de/a", "https://www.shop.de/b"}, repository.sitespeedURLs)
}

func TestUpdateSitespeedSettingsAllowsStorefrontDomains(t *testing.T) {
	repository := &stubRepository{environment: Environment{
		ID: 20, OrganizationID: "org-1", URL: "https://www.shop.de",
		SalesChannelDomains: []string{"https://www.shop.at"},
	}}
	service := NewService(repository, &stubAuthorizer{member: true}, &stubEnvironmentGateway{}, &stubJobDispatcher{}, nil)

	require.NoError(t, service.UpdateSitespeedSettings(t.Context(), "user-1", 20, true, []string{"https://shop.de/", "https://shop.at/sale"}))
	require.ErrorIs(t, service.UpdateSitespeedSettings(t.Context(), "user-1", 20, true, []string{"https://shop.fr/"}), sitespeed.ErrURLOutsideShop)
}

func TestShopChangesThatNeedOwnerOrAdmin(t *testing.T) {
	newURL := "https://new.example.com"
	secret := "new-secret"
	name := "Renamed"
	newService := func() (*Service, *stubRepository, *stubEnvironmentGateway) {
		repository := &stubRepository{
			shop: Shop{ID: 10, OrganizationID: "org-1"},
			environment: Environment{
				ID: 20, OrganizationID: "org-1", ShopID: 10,
				URL: "https://old.example.com", ClientID: "old-client", EncryptedClientSecret: "old-encrypted",
			},
		}
		gateway := &stubEnvironmentGateway{encryptedSecret: "new-encrypted"}
		return NewService(repository, &stubAuthorizer{member: true, plainMember: true}, gateway, &stubJobDispatcher{}, nil), repository, gateway
	}

	t.Run("delete shop", func(t *testing.T) {
		service, repository, _ := newService()
		require.ErrorIs(t, service.DeleteShop(t.Context(), "user-1", "org-1", 10), ErrManagerRequired)
		assert.Equal(t, 0, repository.deleteShopCalls)
	})
	t.Run("delete environment", func(t *testing.T) {
		service, repository, _ := newService()
		require.ErrorIs(t, service.DeleteEnvironment(t.Context(), "user-1", 20), ErrManagerRequired)
		assert.Equal(t, 0, repository.deleteEnvironmentCalls)
	})
	t.Run("read logs", func(t *testing.T) {
		service, _, gateway := newService()
		_, err := service.LogFiles(t.Context(), "user-1", 20)
		require.ErrorIs(t, err, ErrManagerRequired)
		_, err = service.LogEntries(t.Context(), "user-1", 20, "prod.log", 0, 10)
		require.ErrorIs(t, err, ErrManagerRequired)
		assert.Equal(t, 0, gateway.logCalls)
	})
	t.Run("change credentials", func(t *testing.T) {
		service, repository, gateway := newService()
		err := service.UpdateEnvironment(t.Context(), UpdateEnvironmentCommand{
			UserID: "user-1", EnvironmentID: 20, ShopID: 10, URL: &newURL, ClientSecret: &secret,
		})
		require.ErrorIs(t, err, ErrManagerRequired)
		assert.Equal(t, 0, repository.updateEnvironmentCalls)
		assert.Equal(t, ConnectionCredentials{}, gateway.credentials, "no connection may be attempted")
	})
	t.Run("members can still rename", func(t *testing.T) {
		service, repository, _ := newService()
		err := service.UpdateEnvironment(t.Context(), UpdateEnvironmentCommand{
			UserID: "user-1", EnvironmentID: 20, ShopID: 10, Name: &name,
		})
		require.NoError(t, err)
		assert.Equal(t, 1, repository.updateEnvironmentCalls)
	})
}

func TestUpdateUptimeInterval(t *testing.T) {
	repository := &stubRepository{environment: Environment{ID: 1, OrganizationID: "org"}}
	service := NewService(repository, &stubAuthorizer{member: true}, &stubEnvironmentGateway{}, &stubJobDispatcher{}, nil)
	service.SetUptimeDefaultInterval(5 * time.Minute)

	bad := 30
	require.ErrorIs(t, service.UpdateUptimeInterval(t.Context(), "user", 1, &bad), uptime.ErrInvalidInterval)
	assert.Zero(t, repository.uptimeIntervalCalls)

	fast := 60
	require.NoError(t, service.UpdateUptimeInterval(t.Context(), "user", 1, &fast))
	assert.Equal(t, 60, *repository.uptimeInterval)
	assert.Equal(t, 5*time.Minute, repository.uptimeDefault)

	outsider := NewService(repository, &stubAuthorizer{member: false}, &stubEnvironmentGateway{}, &stubJobDispatcher{}, nil)
	require.ErrorIs(t, outsider.UpdateUptimeInterval(t.Context(), "user", 1, &fast), ErrNotAuthorized)
}

func TestCreateUptimeMaintenance(t *testing.T) {
	repository := &stubRepository{environment: Environment{ID: 1, OrganizationID: "org"}}
	service := NewService(repository, &stubAuthorizer{member: true}, &stubEnvironmentGateway{}, &stubJobDispatcher{}, nil)
	start := time.Now().Add(time.Hour)

	_, err := service.CreateUptimeMaintenance(t.Context(), "user", 1, uptime.Maintenance{StartsAt: start, EndsAt: start.Add(-time.Minute)})
	require.ErrorIs(t, err, uptime.ErrInvalidMaintenance)
	assert.Empty(t, repository.createdMaintenance)

	_, err = service.CreateUptimeMaintenance(t.Context(), "user", 1, uptime.Maintenance{StartsAt: start, EndsAt: start.Add(time.Hour)})
	require.NoError(t, err)
	assert.Len(t, repository.createdMaintenance, 1)

	repository.upcomingMaintenance = uptime.MaxUpcomingMaintenance
	_, err = service.CreateUptimeMaintenance(t.Context(), "user", 1, uptime.Maintenance{StartsAt: start, EndsAt: start.Add(time.Hour)})
	require.ErrorIs(t, err, uptime.ErrTooManyMaintenance)
}
