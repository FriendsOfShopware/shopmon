package environment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/config"
	"github.com/friendsofshopware/shopmon/api/internal/database"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring/uptime"
	"github.com/friendsofshopware/shopmon/api/internal/ptr"
	"github.com/friendsofshopware/shopmon/api/internal/shopware"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/sync/errgroup"
)

var (
	ErrNotFound      = errors.New("environment not found")
	ErrNotAuthorized = errors.New("not authorized for organization")
)

type MembershipAuthorizer interface {
	IsMember(ctx context.Context, userID, organizationID string) (bool, error)
}

type Service struct {
	queries    *queries.Queries
	authorizer MembershipAuthorizer
	config     *config.Config
}

func NewService(q *queries.Queries, authorizer MembershipAuthorizer, cfg *config.Config) *Service {
	return &Service{queries: q, authorizer: authorizer, config: cfg}
}

func (s *Service) OrganizationEnvironments(ctx context.Context, userID, organizationID string) ([]api.AccountEnvironment, error) {
	member, err := s.authorizer.IsMember(ctx, userID, organizationID)
	if err != nil {
		return nil, fmt.Errorf("authorize organization membership: %w", err)
	}
	if !member {
		return nil, ErrNotAuthorized
	}
	rows, err := s.queries.ListEnvironmentsByOrganization(ctx, organizationID)
	if err != nil {
		return nil, fmt.Errorf("list organization environments: %w", err)
	}
	return toAccountEnvironments(rows), nil
}

func (s *Service) OrganizationShops(ctx context.Context, userID, organizationID string) ([]api.Shop, error) {
	member, err := s.authorizer.IsMember(ctx, userID, organizationID)
	if err != nil {
		return nil, fmt.Errorf("authorize organization membership: %w", err)
	}
	if !member {
		return nil, ErrNotAuthorized
	}
	rows, err := s.queries.ListShopsByOrganization(ctx, organizationID)
	if err != nil {
		return nil, fmt.Errorf("list organization shops: %w", err)
	}
	result := make([]api.Shop, 0, len(rows))
	for _, row := range rows {
		result = append(result, api.Shop{
			Id:                   int(row.ID),
			Name:                 row.Name,
			Description:          row.Description,
			GitUrl:               row.GitUrl,
			OrganizationId:       row.OrganizationID,
			DefaultEnvironmentId: int32PointerToInt(row.DefaultEnvironmentID),
		})
	}
	return result, nil
}

func (s *Service) Detail(ctx context.Context, userID string, environmentID int32, requestedLanguage *string, subscribed bool) (api.EnvironmentDetail, error) {
	environment, err := s.queries.GetEnvironmentByID(ctx, environmentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.EnvironmentDetail{}, ErrNotFound
		}
		return api.EnvironmentDetail{}, fmt.Errorf("get environment: %w", err)
	}
	member, err := s.authorizer.IsMember(ctx, userID, environment.OrganizationID)
	if err != nil {
		return api.EnvironmentDetail{}, fmt.Errorf("authorize environment organization: %w", err)
	}
	if !member {
		return api.EnvironmentDetail{}, ErrNotAuthorized
	}

	aggregate, err := s.loadAggregate(ctx, environmentID, shopware.ContentLanguage(requestedLanguage))
	if err != nil {
		return api.EnvironmentDetail{}, err
	}
	aggregate.subscribed = subscribed
	return s.buildDetail(&environment, aggregate)
}

type detailAggregate struct {
	extensions     []api.EnvironmentExtension
	tasks          []queries.EnvironmentScheduledTask
	queues         []queries.EnvironmentQueue
	cache          *queries.EnvironmentCache
	uptime         *queries.EnvironmentUptime
	checks         []queries.EnvironmentCheck
	scrapeIssues   []queries.EnvironmentScrapeIssue
	sitespeeds     []queries.EnvironmentSitespeed
	changelogCount int32
	deployCount    int32
	// openAccountFindings drives the account tab badge, so the detail page
	// needs no second request to know whether anything is waiting.
	openAccountFindings int32
	accountState        string
	lastDeployAt        pgtype.Timestamp
	subscribed          bool
}

func (s *Service) loadAggregate(ctx context.Context, environmentID int32, language string) (detailAggregate, error) {
	var aggregate detailAggregate
	group, groupCtx := errgroup.WithContext(ctx)

	group.Go(func() error {
		extensions, err := s.loadExtensions(groupCtx, environmentID, language)
		aggregate.extensions = extensions
		return err
	})
	group.Go(func() error {
		rows, err := s.queries.GetEnvironmentScheduledTasks(groupCtx, environmentID)
		if err != nil {
			return fmt.Errorf("get environment scheduled tasks: %w", err)
		}
		aggregate.tasks = rows
		return nil
	})
	group.Go(func() error {
		rows, err := s.queries.GetEnvironmentQueues(groupCtx, environmentID)
		if err != nil {
			return fmt.Errorf("get environment queues: %w", err)
		}
		aggregate.queues = rows
		return nil
	})
	group.Go(func() error {
		row, err := s.queries.GetEnvironmentCache(groupCtx, environmentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("get environment cache: %w", err)
		}
		aggregate.cache = &row
		return nil
	})
	group.Go(func() error {
		row, err := s.queries.GetEnvironmentUptime(groupCtx, environmentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("get environment uptime: %w", err)
		}
		aggregate.uptime = &row
		return nil
	})
	group.Go(func() error {
		rows, err := s.queries.GetEnvironmentChecks(groupCtx, environmentID)
		if err != nil {
			return fmt.Errorf("get environment checks: %w", err)
		}
		aggregate.checks = rows
		return nil
	})
	group.Go(func() error {
		rows, err := s.queries.GetEnvironmentScrapeIssues(groupCtx, environmentID)
		if err != nil {
			return fmt.Errorf("get environment scrape issues: %w", err)
		}
		aggregate.scrapeIssues = rows
		return nil
	})
	group.Go(func() error {
		rows, err := s.queries.GetEnvironmentSitespeeds(groupCtx, &environmentID)
		if err != nil {
			return fmt.Errorf("get environment sitespeeds: %w", err)
		}
		aggregate.sitespeeds = rows
		return nil
	})
	group.Go(func() error {
		count, err := s.queries.CountOpenEnvironmentAccountFindings(groupCtx, environmentID)
		if err != nil {
			return fmt.Errorf("count open account findings: %w", err)
		}
		aggregate.openAccountFindings = count
		return nil
	})
	group.Go(func() error {
		state, err := s.accountMonitoringState(groupCtx, environmentID)
		if err != nil {
			return err
		}
		aggregate.accountState = state
		return nil
	})
	group.Go(func() error {
		count, err := s.queries.CountEnvironmentChangelogs(groupCtx, &environmentID)
		if err != nil {
			return fmt.Errorf("count environment changelogs: %w", err)
		}
		aggregate.changelogCount = count
		return nil
	})
	group.Go(func() error {
		count, err := s.queries.CountEnvironmentDeployments(groupCtx, environmentID)
		if err != nil {
			return fmt.Errorf("count environment deployments: %w", err)
		}
		aggregate.deployCount = count
		return nil
	})
	group.Go(func() error {
		createdAt, err := s.queries.GetEnvironmentLastDeploymentAt(groupCtx, environmentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("get environment last deployment: %w", err)
		}
		aggregate.lastDeployAt = createdAt
		return nil
	})

	if err := group.Wait(); err != nil {
		return detailAggregate{}, err
	}
	return aggregate, nil
}

func (s *Service) loadExtensions(ctx context.Context, environmentID int32, language string) ([]api.EnvironmentExtension, error) {
	storeRows, err := s.queries.GetEnvironmentStoreExtensions(ctx, queries.GetEnvironmentStoreExtensionsParams{
		EnvironmentID: environmentID,
		Language:      language,
	})
	if err != nil {
		return nil, fmt.Errorf("get environment store extensions: %w", err)
	}
	unknownRows, err := s.queries.GetEnvironmentExtensions(ctx, environmentID)
	if err != nil {
		return nil, fmt.Errorf("get environment extensions: %w", err)
	}
	changelogRows, err := s.queries.GetEnvironmentStoreExtensionChangelogs(ctx, queries.GetEnvironmentStoreExtensionChangelogsParams{
		EnvironmentID: environmentID,
		Language:      language,
	})
	if err != nil {
		return nil, fmt.Errorf("get environment store extension changelogs: %w", err)
	}
	return mergeEnvironmentExtensions(storeRows, unknownRows, changelogRows), nil
}

func (s *Service) buildDetail(environment *queries.GetEnvironmentByIDRow, aggregate detailAggregate) (api.EnvironmentDetail, error) {
	var ignores *[]string
	if len(environment.Ignores) > 0 {
		var values []string
		if err := json.Unmarshal(environment.Ignores, &values); err != nil {
			return api.EnvironmentDetail{}, fmt.Errorf("decode environment ignores: %w", err)
		}
		ignores = &values
	}

	var sitespeedURLs *[]string
	if len(environment.SitespeedUrls) > 0 {
		var values []string
		if err := json.Unmarshal(environment.SitespeedUrls, &values); err != nil {
			return api.EnvironmentDetail{}, fmt.Errorf("decode sitespeed URLs: %w", err)
		}
		sitespeedURLs = &values
	}

	var lastChangelog *api.AccountChangelog
	if len(environment.LastChangelog) > 0 {
		var changelog api.AccountChangelog
		if err := json.Unmarshal(environment.LastChangelog, &changelog); err != nil {
			return api.EnvironmentDetail{}, fmt.Errorf("decode last changelog: %w", err)
		}
		if !changelog.Date.IsZero() {
			if changelog.EnvironmentShopName == "" {
				changelog.EnvironmentShopName = ptr.Deref(environment.ShopName)
			}
			lastChangelog = &changelog
		}
	}

	shopID := int(environment.ShopID)
	var shopIDPointer *int
	if environment.ShopID > 0 {
		shopIDPointer = &shopID
	}

	return api.EnvironmentDetail{
		Id:                       int(environment.ID),
		Name:                     environment.Name,
		Url:                      environment.Url,
		Favicon:                  environment.Favicon,
		Status:                   environment.Status,
		ShopwareVersion:          environment.ShopwareVersion,
		PhpVersion:               environment.PhpVersion,
		DatabaseVersion:          environment.DatabaseVersion,
		LastScrapedAt:            database.TimePtr(environment.LastScrapedAt),
		LastScrapedError:         environment.LastScrapedError,
		OrganizationId:           environment.OrganizationID,
		OrganizationName:         environment.OrganizationName,
		ShopId:                   shopIDPointer,
		ShopName:                 environment.ShopName,
		ShopDescription:          environment.ShopDescription,
		EnvironmentImage:         environment.EnvironmentImage,
		EnvironmentToken:         environment.EnvironmentToken,
		Ignores:                  ignores,
		CreatedAt:                database.Time(environment.CreatedAt),
		SitespeedEnabled:         environment.SitespeedEnabled,
		AccountMonitoringEnabled: environment.AccountMonitoringEnabled,
		AccountMonitoringState:   accountMonitoringState(environment.AccountMonitoringEnabled, aggregate.accountState),
		OpenAccountFindings:      int(aggregate.openAccountFindings),
		SitespeedDetailUrl:       sitespeedDetailURL(s.config, environment.ID, environment.SitespeedEnabled),
		SitespeedUrls:            sitespeedURLs,
		TaskGraceMinutes:         int(environment.TaskGraceMinutes),
		Extensions:               aggregate.extensions,
		ScheduledTasks:           mapEnvironmentScheduledTasks(aggregate.tasks),
		Queues:                   mapEnvironmentQueues(aggregate.queues),
		Cache:                    mapEnvironmentCache(aggregate.cache),
		Uptime:                   s.mapEnvironmentUptime(aggregate.uptime),
		Checks:                   mapEnvironmentChecks(aggregate.checks),
		ScrapeIssues:             mapEnvironmentScrapeIssues(aggregate.scrapeIssues),
		Sitespeeds:               mapEnvironmentSitespeeds(aggregate.sitespeeds),
		ChangelogsCount:          int(aggregate.changelogCount),
		DeploymentsCount:         int(aggregate.deployCount),
		LastDeploymentAt:         database.TimePtr(aggregate.lastDeployAt),
		LastChangelog:            lastChangelog,
		Subscribed:               aggregate.subscribed,
	}, nil
}

// mapEnvironmentUptime returns nil while the uptime loop is switched off: the
// stored row is then only the last result, not a live status.
func (s *Service) mapEnvironmentUptime(row *queries.EnvironmentUptime) *api.EnvironmentUptime {
	// No live status while checks are off or have stopped: the stored one
	// would be shown as current.
	if row == nil || !row.LastCheckedAt.Valid || !s.config.UptimeEnabled || uptime.Stale(row.LastCheckedAt.Time, time.Now().UTC()) {
		return nil
	}
	return &api.EnvironmentUptime{
		Status:          row.Status,
		LastCheckedAt:   database.TimePtr(row.LastCheckedAt),
		LastStatusCode:  int32PointerToInt(row.LastStatusCode),
		LastLatencyMs:   int32PointerToInt(row.LastLatencyMs),
		LastError:       row.LastError,
		StatusChangedAt: database.TimePtr(row.StatusChangedAt),
		Blocked:         row.ConsecutiveBlocked >= uptime.BlockedThreshold,
	}
}

func sitespeedDetailURL(cfg *config.Config, environmentID int32, enabled bool) *string {
	if !enabled || cfg.SitespeedEndpoint == "" {
		return nil
	}
	value := fmt.Sprintf("%s/result/%senvironment-%d/index.html", cfg.SitespeedEndpoint, cfg.SitespeedPrefix, environmentID)
	return &value
}

func int32PointerToInt(value *int32) *int {
	if value == nil {
		return nil
	}
	converted := int(*value)
	return &converted
}

// Changelogs returns a page of recorded changelog entries for an environment,
// most recent first, alongside the total number of entries.
func (s *Service) Changelogs(ctx context.Context, userID string, environmentID, limit, offset int32) (api.EnvironmentChangelogsResponse, error) {
	environment, err := s.queries.GetEnvironmentByID(ctx, environmentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return api.EnvironmentChangelogsResponse{}, ErrNotFound
		}
		return api.EnvironmentChangelogsResponse{}, fmt.Errorf("get environment: %w", err)
	}
	member, err := s.authorizer.IsMember(ctx, userID, environment.OrganizationID)
	if err != nil {
		return api.EnvironmentChangelogsResponse{}, fmt.Errorf("authorize organization membership: %w", err)
	}
	if !member {
		return api.EnvironmentChangelogsResponse{}, ErrNotAuthorized
	}

	var (
		rows  []queries.EnvironmentChangelog
		total int32
	)
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		result, err := s.queries.GetEnvironmentChangelogs(groupCtx, queries.GetEnvironmentChangelogsParams{
			EnvironmentID: &environmentID,
			Limit:         limit,
			Offset:        offset,
		})
		if err != nil {
			return fmt.Errorf("get environment changelogs: %w", err)
		}
		rows = result
		return nil
	})
	group.Go(func() error {
		count, err := s.queries.CountEnvironmentChangelogs(groupCtx, &environmentID)
		if err != nil {
			return fmt.Errorf("count environment changelogs: %w", err)
		}
		total = count
		return nil
	})
	if err := group.Wait(); err != nil {
		return api.EnvironmentChangelogsResponse{}, err
	}

	entries, err := mapEnvironmentChangelogs(&environment, rows)
	if err != nil {
		return api.EnvironmentChangelogsResponse{}, fmt.Errorf("map environment changelogs: %w", err)
	}
	return api.EnvironmentChangelogsResponse{Entries: entries, Total: int(total)}, nil
}

// StatusEvents returns the recent status change timeline for an environment.
func (s *Service) StatusEvents(ctx context.Context, userID string, environmentID int32) ([]api.StatusEvent, error) {
	environment, err := s.queries.GetEnvironmentByID(ctx, environmentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get environment: %w", err)
	}
	member, err := s.authorizer.IsMember(ctx, userID, environment.OrganizationID)
	if err != nil {
		return nil, fmt.Errorf("authorize organization membership: %w", err)
	}
	if !member {
		return nil, ErrNotAuthorized
	}

	rows, err := s.queries.ListEnvironmentStatusEvents(ctx, environmentID)
	if err != nil {
		return nil, fmt.Errorf("list environment status events: %w", err)
	}

	events := make([]api.StatusEvent, 0, len(rows))
	for _, row := range rows {
		reasons := []api.StatusReason{}
		if len(row.Reasons) > 0 {
			if err := json.Unmarshal(row.Reasons, &reasons); err != nil {
				reasons = []api.StatusReason{}
			}
		}
		events = append(events, api.StatusEvent{
			Id:        int(row.ID),
			OldStatus: row.OldStatus,
			NewStatus: row.NewStatus,
			Reasons:   reasons,
			CreatedAt: database.Time(row.CreatedAt),
		})
	}
	return events, nil
}
