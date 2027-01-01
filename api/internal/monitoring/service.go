package monitoring

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/monitoring/sitespeed"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/uptime"
)

var (
	// ErrManagerRequired marks an action that only organization owners
	// and admins may take.
	ErrManagerRequired            = errors.New("organization owner or admin required")
	ErrNotAuthorized              = errors.New("not authorized for organization")
	ErrShopNotFound               = errors.New("shop not found")
	ErrEnvironmentNotFound        = errors.New("environment not found")
	ErrShopOrganizationMismatch   = errors.New("shop does not belong to organization")
	ErrDefaultEnvironmentNotFound = errors.New("default environment not found")
	ErrDefaultEnvironmentMismatch = errors.New("default environment does not belong to shop")
	ErrShopHasEnvironments        = errors.New("shop has existing environments")
	ErrConnectionFailed           = errors.New("shop connection failed")
	ErrCredentialDecryption       = errors.New("credential decryption failed")
	ErrRemoteOperation            = errors.New("remote environment operation failed")
	ErrInvalidTaskGrace           = errors.New("task overdue grace period out of range")
	ErrClientSecretRequired       = errors.New("client secret required when changing shop URL or client ID")
)

const deploymentOutputCleanupTimeout = 30 * time.Second

// accountRefreshTimeout bounds queueing the scrape after a batch
// acknowledgement, which runs detached from the request.
const accountRefreshTimeout = 10 * time.Second

// MaxTaskGraceMinutes is not a policy limit on how long a grace period may be —
// it is the point where the value stops surviving the round trip. Above it the
// minutes no longer fit the integer column, and multiplying them by time.Minute
// overflows time.Duration, so the checks would judge tasks against a different
// (or negative) period than the one that was saved.
const MaxTaskGraceMinutes int32 = int32(math.MaxInt64 / int64(time.Minute))

type Shop struct {
	ID                   int32
	OrganizationID       string
	Name                 string
	Description          *string
	GitURL               *string
	DefaultEnvironmentID *int32
}

type Environment struct {
	ID                    int32
	OrganizationID        string
	ShopID                int32
	Name                  string
	URL                   string
	ClientID              string
	EncryptedClientSecret string
	ShopwareVersion       string
	EnvironmentToken      string
	Ignores               []string
	// TaskGraceMinutes is how many minutes a scheduled task may run past
	// its next execution time before the health check flags it as overdue.
	TaskGraceMinutes int32
	// SalesChannelDomains are the storefront URLs configured in the shop, as
	// read by the last successful scrape.
	SalesChannelDomains []string
}

type CreateEnvironmentRecord struct {
	OrganizationID        string
	ShopID                int32
	Name                  string
	URL                   string
	ClientID              string
	EncryptedClientSecret string
	ShopwareVersion       string
	EnvironmentToken      string
}

type CreateShopRecord struct {
	OrganizationID string
	Name           string
	Description    *string
	GitURL         *string
}

type Repository interface {
	FindShop(ctx context.Context, shopID int32) (Shop, error)
	FindEnvironment(ctx context.Context, environmentID int32) (Environment, error)
	CreateShopWithEnvironment(ctx context.Context, shop CreateShopRecord, environment CreateEnvironmentRecord) (shopID, environmentID int32, err error)
	CreateEnvironment(ctx context.Context, environment CreateEnvironmentRecord) (int32, error)
	UpdateShop(ctx context.Context, shop Shop, defaultEnvironmentID *int32) error
	CountShopEnvironments(ctx context.Context, shopID int32) (int32, error)
	DeleteShop(ctx context.Context, shopID int32, organizationID string) error
	UpdateEnvironment(ctx context.Context, environment Environment) error
	DeleteEnvironment(ctx context.Context, environmentID int32) error
	ListDeploymentIDs(ctx context.Context, environmentID int32) ([]int32, error)
	UpdateSitespeedSettings(ctx context.Context, environmentID int32, enabled bool, urls []string) error
	// SetUptimeInterval stores the environment's check interval; nil keeps
	// the worker default.
	SetUptimeInterval(ctx context.Context, environmentID int32, seconds *int, defaultInterval time.Duration, now time.Time) error
	// CreateUptimeMaintenance adds a window, or returns
	// uptime.ErrTooManyMaintenance when maxUpcoming windows have not ended.
	CreateUptimeMaintenance(ctx context.Context, environmentID int32, window uptime.Maintenance, userID string, now time.Time, maxUpcoming int) (int32, error)
	// DeleteUptimeMaintenance returns uptime.ErrMaintenanceNotFound when the
	// window does not belong to the environment.
	DeleteUptimeMaintenance(ctx context.Context, environmentID, windowID int32) error
	SubscribeEnvironment(ctx context.Context, userID string, environmentID int32) error
	UnsubscribeEnvironment(ctx context.Context, userID string, environmentID int32) error
	IsEnvironmentSubscribed(ctx context.Context, userID string, environmentID int32) (bool, error)
	// AcknowledgeAccountEvent returns ErrAccountEventNotFound,
	// ErrAccountEventAlreadyAcknowledged or ErrAccountEventChanged when
	// nothing was acknowledged.
	AcknowledgeAccountEvent(ctx context.Context, environmentID int32, eventID int64, revision int32, userID string, note *string) error
	// AcknowledgeAccountEvents acknowledges every event whose revision still
	// matches and returns how many that were, also alongside an error. The
	// others are left untouched.
	AcknowledgeAccountEvents(ctx context.Context, environmentID int32, events []ReviewedAccountEvent, userID string, note *string) (int, error)
	// SetAccountMonitoring also acknowledges open findings when disabling (they
	// would otherwise stay red with no tab left to clear them from) and clears
	// the baseline when enabling (so the next scrape seeds instead of
	// reporting everything that changed while it was off).
	SetAccountMonitoring(ctx context.Context, environmentID int32, enabled bool, userID string) error
}

type MembershipAuthorizer interface {
	IsMember(ctx context.Context, userID, organizationID string) (bool, error)
	// CanManage reports whether the user is an owner or admin.
	CanManage(ctx context.Context, userID, organizationID string) (bool, error)
}

type ConnectionCredentials struct {
	URL              string
	ClientID         string
	ClientSecret     string
	EnvironmentToken string
}

type StoredCredentials struct {
	URL                   string
	ClientID              string
	EncryptedClientSecret string
	EnvironmentToken      string
}

type ShopInfo struct {
	Version string `json:"version"`
}

type EnvironmentGateway interface {
	ValidateConnection(ctx context.Context, credentials ConnectionCredentials) (ShopInfo, error)
	EncryptSecret(secret string) (string, error)
	ClearCache(ctx context.Context, credentials StoredCredentials) error
	RescheduleTask(ctx context.Context, credentials StoredCredentials, taskID string, nextExecution time.Time) error
	// LogFiles and LogEntries return ErrLogsUnsupported, ErrLogFileNotFound or
	// a *LogPrivilegeError when the shop cannot answer.
	LogFiles(ctx context.Context, credentials StoredCredentials) ([]string, error)
	LogEntries(ctx context.Context, credentials StoredCredentials, file string, offset, limit int) (LogPage, error)
}

type JobDispatcher interface {
	DispatchEnvironmentScrape(ctx context.Context, environmentID int32) error
	DispatchSitespeedScrape(ctx context.Context, environmentID int32) error
}

type DeploymentOutputStore interface {
	DeleteDeploymentOutput(ctx context.Context, deploymentID int) error
}

type Service struct {
	// uptimeInterval is the worker's default check interval.
	uptimeInterval time.Duration
	repository     Repository
	authorizer     MembershipAuthorizer
	environments   EnvironmentGateway
	jobs           JobDispatcher
	outputs        DeploymentOutputStore
}

func NewService(repository Repository, authorizer MembershipAuthorizer, environments EnvironmentGateway, jobs JobDispatcher, outputs DeploymentOutputStore) *Service {
	return &Service{
		repository:   repository,
		authorizer:   authorizer,
		environments: environments,
		jobs:         jobs,
		outputs:      outputs,
	}
}

type CreateShopCommand struct {
	UserID           string
	OrganizationID   string
	Name             string
	Description      *string
	GitURL           *string
	EnvironmentName  string
	EnvironmentURL   string
	ClientID         string
	ClientSecret     string
	EnvironmentToken string
}

type CreateShopResult struct {
	ShopID        int32
	EnvironmentID int32
}

func (s *Service) CreateShop(ctx context.Context, cmd CreateShopCommand) (CreateShopResult, error) {
	if err := s.authorize(ctx, cmd.UserID, cmd.OrganizationID); err != nil {
		return CreateShopResult{}, err
	}

	token, err := ensureEnvironmentToken(cmd.EnvironmentToken)
	if err != nil {
		return CreateShopResult{}, err
	}
	cmd.EnvironmentToken = token

	shopInfo, err := s.environments.ValidateConnection(ctx, ConnectionCredentials{
		URL:              cmd.EnvironmentURL,
		ClientID:         cmd.ClientID,
		ClientSecret:     cmd.ClientSecret,
		EnvironmentToken: cmd.EnvironmentToken,
	})
	if err != nil {
		return CreateShopResult{}, fmt.Errorf("%w: %w", ErrConnectionFailed, err)
	}

	encryptedSecret, err := s.environments.EncryptSecret(cmd.ClientSecret)
	if err != nil {
		return CreateShopResult{}, fmt.Errorf("encrypt environment secret: %w", err)
	}

	shopID, environmentID, err := s.repository.CreateShopWithEnvironment(ctx, CreateShopRecord{
		OrganizationID: cmd.OrganizationID,
		Name:           cmd.Name,
		Description:    cmd.Description,
		GitURL:         cmd.GitURL,
	}, CreateEnvironmentRecord{
		OrganizationID:        cmd.OrganizationID,
		Name:                  cmd.EnvironmentName,
		URL:                   cmd.EnvironmentURL,
		ClientID:              cmd.ClientID,
		EncryptedClientSecret: encryptedSecret,
		ShopwareVersion:       shopInfo.Version,
		EnvironmentToken:      cmd.EnvironmentToken,
	})
	if err != nil {
		return CreateShopResult{}, fmt.Errorf("create shop with environment: %w", err)
	}

	s.dispatchInitialScrape(ctx, environmentID)
	return CreateShopResult{ShopID: shopID, EnvironmentID: environmentID}, nil
}

type CreateEnvironmentCommand struct {
	UserID           string
	ShopID           int32
	Name             string
	URL              string
	ClientID         string
	ClientSecret     string
	EnvironmentToken string
}

func (s *Service) CreateEnvironment(ctx context.Context, cmd CreateEnvironmentCommand) (int32, error) {
	shop, err := s.repository.FindShop(ctx, cmd.ShopID)
	if err != nil {
		return 0, err
	}
	if err := s.authorize(ctx, cmd.UserID, shop.OrganizationID); err != nil {
		return 0, err
	}

	token, err := ensureEnvironmentToken(cmd.EnvironmentToken)
	if err != nil {
		return 0, err
	}
	cmd.EnvironmentToken = token

	shopInfo, err := s.environments.ValidateConnection(ctx, ConnectionCredentials{
		URL:              cmd.URL,
		ClientID:         cmd.ClientID,
		ClientSecret:     cmd.ClientSecret,
		EnvironmentToken: cmd.EnvironmentToken,
	})
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrConnectionFailed, err)
	}
	encryptedSecret, err := s.environments.EncryptSecret(cmd.ClientSecret)
	if err != nil {
		return 0, fmt.Errorf("encrypt environment secret: %w", err)
	}

	environmentID, err := s.repository.CreateEnvironment(ctx, CreateEnvironmentRecord{
		OrganizationID:        shop.OrganizationID,
		ShopID:                cmd.ShopID,
		Name:                  cmd.Name,
		URL:                   cmd.URL,
		ClientID:              cmd.ClientID,
		EncryptedClientSecret: encryptedSecret,
		ShopwareVersion:       shopInfo.Version,
		EnvironmentToken:      cmd.EnvironmentToken,
	})
	if err != nil {
		return 0, fmt.Errorf("create environment: %w", err)
	}

	s.dispatchInitialScrape(ctx, environmentID)
	return environmentID, nil
}

// Preserve client-generated tokens already displayed during environment setup.
func ensureEnvironmentToken(token string) (string, error) {
	if token != "" {
		return token, nil
	}
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", fmt.Errorf("generate environment token: %w", err)
	}
	return hex.EncodeToString(value), nil
}

type UpdateShopCommand struct {
	UserID               string
	OrganizationID       string
	ShopID               int32
	Name                 *string
	Description          *string
	GitURL               *string
	DefaultEnvironmentID *int32
}

func (s *Service) UpdateShop(ctx context.Context, cmd UpdateShopCommand) error {
	if err := s.authorize(ctx, cmd.UserID, cmd.OrganizationID); err != nil {
		return err
	}
	shop, err := s.repository.FindShop(ctx, cmd.ShopID)
	if err != nil {
		return err
	}
	if shop.OrganizationID != cmd.OrganizationID {
		return ErrShopOrganizationMismatch
	}
	if cmd.Name != nil {
		shop.Name = *cmd.Name
	}
	if cmd.Description != nil {
		shop.Description = cmd.Description
	}
	if cmd.GitURL != nil {
		shop.GitURL = cmd.GitURL
	}

	if cmd.DefaultEnvironmentID != nil {
		environment, err := s.repository.FindEnvironment(ctx, *cmd.DefaultEnvironmentID)
		if errors.Is(err, ErrEnvironmentNotFound) {
			return ErrDefaultEnvironmentNotFound
		}
		if err != nil {
			return fmt.Errorf("find default environment: %w", err)
		}
		if environment.ShopID != cmd.ShopID || environment.OrganizationID != cmd.OrganizationID {
			return ErrDefaultEnvironmentMismatch
		}
	}

	if err := s.repository.UpdateShop(ctx, shop, cmd.DefaultEnvironmentID); err != nil {
		return fmt.Errorf("update shop: %w", err)
	}
	return nil
}

func (s *Service) DeleteShop(ctx context.Context, userID, organizationID string, shopID int32) error {
	if err := s.authorize(ctx, userID, organizationID); err != nil {
		return err
	}
	if err := s.requireManager(ctx, userID, organizationID); err != nil {
		return err
	}
	shop, err := s.repository.FindShop(ctx, shopID)
	if err != nil {
		return err
	}
	if shop.OrganizationID != organizationID {
		return ErrShopOrganizationMismatch
	}

	count, err := s.repository.CountShopEnvironments(ctx, shopID)
	if err != nil {
		return fmt.Errorf("count shop environments: %w", err)
	}
	if count > 0 {
		return ErrShopHasEnvironments
	}
	if err := s.repository.DeleteShop(ctx, shopID, organizationID); err != nil {
		return fmt.Errorf("delete shop: %w", err)
	}
	return nil
}

type UpdateEnvironmentCommand struct {
	UserID        string
	EnvironmentID int32
	ShopID        int32
	Name          *string
	URL           *string
	ClientID      *string
	ClientSecret  *string
	Ignores       *[]string
	// TaskGraceMinutes replaces the environment's overdue grace period
	// when set. Rejected outside [0, MaxTaskGraceMinutes].
	TaskGraceMinutes *int32
}

func (s *Service) UpdateEnvironment(ctx context.Context, cmd UpdateEnvironmentCommand) error {
	environment, err := s.authorizedEnvironment(ctx, cmd.UserID, cmd.EnvironmentID)
	if err != nil {
		return err
	}
	if cmd.ShopID != environment.ShopID {
		shop, err := s.repository.FindShop(ctx, cmd.ShopID)
		if err != nil {
			return fmt.Errorf("find target shop: %w", err)
		}
		if shop.OrganizationID != environment.OrganizationID {
			return ErrShopOrganizationMismatch
		}
		environment.ShopID = cmd.ShopID
	}
	if cmd.Name != nil {
		environment.Name = *cmd.Name
	}
	// The stored secret is only ever sent to the URL and client ID it was
	// validated with. Changing either needs the secret again, so it can be
	// checked against the new target before any request carries it there.
	targetChanged := (cmd.URL != nil && strings.TrimRight(*cmd.URL, "/") != strings.TrimRight(environment.URL, "/")) ||
		(cmd.ClientID != nil && *cmd.ClientID != environment.ClientID)
	if targetChanged && (cmd.ClientSecret == nil || *cmd.ClientSecret == "") {
		return ErrClientSecretRequired
	}
	if targetChanged || (cmd.ClientSecret != nil && *cmd.ClientSecret != "") {
		if err := s.requireManager(ctx, cmd.UserID, environment.OrganizationID); err != nil {
			return err
		}
	}
	if cmd.URL != nil {
		environment.URL = *cmd.URL
	}
	if cmd.ClientID != nil {
		environment.ClientID = *cmd.ClientID
	}
	if cmd.ClientSecret != nil {
		if _, err := s.environments.ValidateConnection(ctx, ConnectionCredentials{
			URL:              environment.URL,
			ClientID:         environment.ClientID,
			ClientSecret:     *cmd.ClientSecret,
			EnvironmentToken: environment.EnvironmentToken,
		}); err != nil {
			return fmt.Errorf("%w: %w", ErrConnectionFailed, err)
		}
		encryptedSecret, err := s.environments.EncryptSecret(*cmd.ClientSecret)
		if err != nil {
			return fmt.Errorf("encrypt environment secret: %w", err)
		}
		environment.EncryptedClientSecret = encryptedSecret
	}
	if cmd.Ignores != nil {
		environment.Ignores = append([]string(nil), (*cmd.Ignores)...)
	}
	if cmd.TaskGraceMinutes != nil {
		if *cmd.TaskGraceMinutes < 0 || *cmd.TaskGraceMinutes > MaxTaskGraceMinutes {
			return ErrInvalidTaskGrace
		}
		environment.TaskGraceMinutes = *cmd.TaskGraceMinutes
	}

	if err := s.repository.UpdateEnvironment(ctx, environment); err != nil {
		return fmt.Errorf("update environment: %w", err)
	}
	return nil
}

func (s *Service) DeleteEnvironment(ctx context.Context, userID string, environmentID int32) error {
	environment, err := s.authorizedEnvironment(ctx, userID, environmentID)
	if err != nil {
		return err
	}
	if err := s.requireManager(ctx, userID, environment.OrganizationID); err != nil {
		return err
	}

	if s.outputs != nil {
		deploymentIDs, err := s.repository.ListDeploymentIDs(ctx, environmentID)
		if err != nil {
			slog.WarnContext(ctx, "failed to list deployment outputs for environment cleanup", "environmentID", environmentID, "error", err)
		} else {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), deploymentOutputCleanupTimeout)
			defer cancel()
			for _, deploymentID := range deploymentIDs {
				if err := cleanupCtx.Err(); err != nil {
					slog.WarnContext(ctx, "stopped deleting deployment outputs", "environmentID", environmentID, "error", err)
					break
				}
				if err := s.outputs.DeleteDeploymentOutput(cleanupCtx, int(deploymentID)); err != nil {
					slog.WarnContext(ctx, "failed to delete deployment output", "deploymentID", deploymentID, "error", err)
				}
			}
		}
	}

	if err := s.repository.DeleteEnvironment(ctx, environmentID); err != nil {
		return fmt.Errorf("delete environment: %w", err)
	}
	return nil
}

func (s *Service) RefreshEnvironment(ctx context.Context, userID string, environmentID int32, sitespeed bool) error {
	if _, err := s.authorizedEnvironment(ctx, userID, environmentID); err != nil {
		return err
	}
	if err := s.jobs.DispatchEnvironmentScrape(ctx, environmentID); err != nil {
		return fmt.Errorf("dispatch environment scrape: %w", err)
	}
	if sitespeed {
		if err := s.jobs.DispatchSitespeedScrape(ctx, environmentID); err != nil {
			slog.WarnContext(ctx, "failed to enqueue sitespeed task", "environmentID", environmentID, "error", err)
		}
	}
	return nil
}

func (s *Service) ClearEnvironmentCache(ctx context.Context, userID string, environmentID int32) error {
	environment, err := s.authorizedEnvironment(ctx, userID, environmentID)
	if err != nil {
		return err
	}
	return s.environments.ClearCache(ctx, storedCredentials(environment))
}

func (s *Service) RescheduleTask(ctx context.Context, userID string, environmentID int32, taskID string) error {
	environment, err := s.authorizedEnvironment(ctx, userID, environmentID)
	if err != nil {
		return err
	}
	return s.environments.RescheduleTask(ctx, storedCredentials(environment), taskID, time.Now().UTC())
}

func (s *Service) UpdateSitespeedSettings(ctx context.Context, userID string, environmentID int32, enabled bool, urls []string) error {
	environment, err := s.authorizedEnvironment(ctx, userID, environmentID)
	if err != nil {
		return err
	}
	normalized, err := sitespeed.NormalizeURLs(urls)
	if err != nil {
		return err
	}
	if err := sitespeed.RestrictToShop(normalized, environment.URL, environment.SalesChannelDomains); err != nil {
		return err
	}
	urls = normalized

	if err := s.repository.UpdateSitespeedSettings(ctx, environmentID, enabled, urls); err != nil {
		return fmt.Errorf("update sitespeed settings: %w", err)
	}
	return nil
}

// SetUptimeDefaultInterval tells the service the worker's default interval,
// so that a shorter interval pulls the next check forward correctly.
func (s *Service) SetUptimeDefaultInterval(interval time.Duration) {
	s.uptimeInterval = interval
}

func (s *Service) UpdateUptimeInterval(ctx context.Context, userID string, environmentID int32, seconds *int) error {
	if _, err := s.authorizedEnvironment(ctx, userID, environmentID); err != nil {
		return err
	}
	if err := uptime.ValidateInterval(seconds); err != nil {
		return err
	}
	interval := s.uptimeInterval
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	if err := s.repository.SetUptimeInterval(ctx, environmentID, seconds, interval, time.Now().UTC()); err != nil {
		return fmt.Errorf("set uptime interval: %w", err)
	}
	return nil
}

func (s *Service) CreateUptimeMaintenance(ctx context.Context, userID string, environmentID int32, window uptime.Maintenance) (int32, error) {
	if _, err := s.authorizedEnvironment(ctx, userID, environmentID); err != nil {
		return 0, err
	}
	now := time.Now().UTC()
	window, err := window.Normalize(now)
	if err != nil {
		return 0, err
	}
	id, err := s.repository.CreateUptimeMaintenance(ctx, environmentID, window, userID, now, uptime.MaxUpcomingMaintenance)
	if err != nil {
		if errors.Is(err, uptime.ErrTooManyMaintenance) {
			return 0, err
		}
		return 0, fmt.Errorf("create uptime maintenance: %w", err)
	}
	return id, nil
}

func (s *Service) DeleteUptimeMaintenance(ctx context.Context, userID string, environmentID, windowID int32) error {
	if _, err := s.authorizedEnvironment(ctx, userID, environmentID); err != nil {
		return err
	}
	if err := s.repository.DeleteUptimeMaintenance(ctx, environmentID, windowID); err != nil {
		// %w keeps not-found sentinels visible to errors.Is.
		return fmt.Errorf("delete uptime maintenance: %w", err)
	}
	return nil
}

func (s *Service) SubscribeToEnvironment(ctx context.Context, userID string, environmentID int32, _ []string) error {
	if _, err := s.authorizedEnvironment(ctx, userID, environmentID); err != nil {
		return err
	}
	if err := s.repository.SubscribeEnvironment(ctx, userID, environmentID); err != nil {
		return fmt.Errorf("subscribe to environment: %w", err)
	}
	return nil
}

func (s *Service) UnsubscribeFromEnvironment(ctx context.Context, userID string, environmentID int32, _ []string) error {
	if _, err := s.authorizedEnvironment(ctx, userID, environmentID); err != nil {
		return err
	}
	if err := s.repository.UnsubscribeEnvironment(ctx, userID, environmentID); err != nil {
		return fmt.Errorf("unsubscribe from environment: %w", err)
	}
	return nil
}

func (s *Service) IsEnvironmentSubscribed(ctx context.Context, userID string, environmentID int32) (bool, error) {
	return s.repository.IsEnvironmentSubscribed(ctx, userID, environmentID)
}

func (s *Service) authorizedEnvironment(ctx context.Context, userID string, environmentID int32) (Environment, error) {
	environment, err := s.repository.FindEnvironment(ctx, environmentID)
	if err != nil {
		return Environment{}, err
	}
	if err := s.authorize(ctx, userID, environment.OrganizationID); err != nil {
		return Environment{}, err
	}
	return environment, nil
}

func (s *Service) authorize(ctx context.Context, userID, organizationID string) error {
	member, err := s.authorizer.IsMember(ctx, userID, organizationID)
	if err != nil {
		return fmt.Errorf("authorize organization membership: %w", err)
	}
	if !member {
		return ErrNotAuthorized
	}
	return nil
}

func (s *Service) dispatchInitialScrape(ctx context.Context, environmentID int32) {
	if err := s.jobs.DispatchEnvironmentScrape(ctx, environmentID); err != nil {
		slog.ErrorContext(ctx, "failed to enqueue initial scrape", "environmentID", environmentID, "error", err)
	}
}

func storedCredentials(environment Environment) StoredCredentials {
	return StoredCredentials{
		URL:                   environment.URL,
		ClientID:              environment.ClientID,
		EncryptedClientSecret: environment.EncryptedClientSecret,
		EnvironmentToken:      environment.EnvironmentToken,
	}
}

func (s *Service) requireManager(ctx context.Context, userID, organizationID string) error {
	allowed, err := s.authorizer.CanManage(ctx, userID, organizationID)
	if err != nil {
		return fmt.Errorf("authorize organization management: %w", err)
	}
	if !allowed {
		return ErrManagerRequired
	}
	return nil
}
