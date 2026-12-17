package postgres

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/monitoring"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct {
	pool    *pgxpool.Pool
	queries *queries.Queries
}

var _ monitoring.Repository = (*Repository)(nil)

func NewRepository(pool *pgxpool.Pool, q *queries.Queries) *Repository {
	return &Repository{pool: pool, queries: q}
}

func (r *Repository) FindShop(ctx context.Context, shopID int32) (monitoring.Shop, error) {
	row, err := r.queries.GetShopByID(ctx, shopID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return monitoring.Shop{}, monitoring.ErrShopNotFound
		}
		return monitoring.Shop{}, fmt.Errorf("get shop: %w", err)
	}
	return monitoring.Shop{
		ID:                   row.ID,
		OrganizationID:       row.OrganizationID,
		Name:                 row.Name,
		Description:          row.Description,
		GitURL:               row.GitUrl,
		DefaultEnvironmentID: row.DefaultEnvironmentID,
	}, nil
}

func (r *Repository) FindEnvironment(ctx context.Context, environmentID int32) (monitoring.Environment, error) {
	row, err := r.queries.GetEnvironmentByID(ctx, environmentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return monitoring.Environment{}, monitoring.ErrEnvironmentNotFound
		}
		return monitoring.Environment{}, fmt.Errorf("get environment: %w", err)
	}

	var ignores []string
	if row.Ignores != nil {
		if err := json.Unmarshal(row.Ignores, &ignores); err != nil {
			return monitoring.Environment{}, fmt.Errorf("decode environment ignores: %w", err)
		}
	}

	return monitoring.Environment{
		ID:                    row.ID,
		OrganizationID:        row.OrganizationID,
		ShopID:                row.ShopID,
		Name:                  row.Name,
		URL:                   row.Url,
		ClientID:              row.ClientID,
		EncryptedClientSecret: row.ClientSecret,
		ShopwareVersion:       row.ShopwareVersion,
		EnvironmentToken:      row.EnvironmentToken,
		Ignores:               ignores,

		TaskGraceMinutes: row.TaskGraceMinutes,
	}, nil
}

func (r *Repository) CreateShopWithEnvironment(ctx context.Context, shop monitoring.CreateShopRecord, environment monitoring.CreateEnvironmentRecord) (int32, int32, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, 0, fmt.Errorf("begin create shop transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	txq := r.queries.WithTx(tx)

	shopID, err := txq.CreateShop(ctx, queries.CreateShopParams{
		OrganizationID: shop.OrganizationID,
		Name:           shop.Name,
		Description:    shop.Description,
		GitUrl:         shop.GitURL,
	})
	if err != nil {
		return 0, 0, fmt.Errorf("create shop: %w", err)
	}
	environment.ShopID = shopID
	environmentID, err := createEnvironment(ctx, txq, environment)
	if err != nil {
		return 0, 0, err
	}
	if err := txq.SetShopDefaultEnvironment(ctx, queries.SetShopDefaultEnvironmentParams{
		DefaultEnvironmentID: &environmentID,
		ID:                   shopID,
		OrganizationID:       shop.OrganizationID,
	}); err != nil {
		return 0, 0, fmt.Errorf("set default environment: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, fmt.Errorf("commit create shop transaction: %w", err)
	}
	return shopID, environmentID, nil
}

func (r *Repository) CreateEnvironment(ctx context.Context, environment monitoring.CreateEnvironmentRecord) (int32, error) {
	return createEnvironment(ctx, r.queries, environment)
}

func createEnvironment(ctx context.Context, q *queries.Queries, environment monitoring.CreateEnvironmentRecord) (int32, error) {
	environmentID, err := q.CreateEnvironment(ctx, queries.CreateEnvironmentParams{
		OrganizationID:   environment.OrganizationID,
		ShopID:           environment.ShopID,
		Name:             environment.Name,
		Url:              environment.URL,
		ClientID:         environment.ClientID,
		ClientSecret:     environment.EncryptedClientSecret,
		ShopwareVersion:  environment.ShopwareVersion,
		EnvironmentToken: environment.EnvironmentToken,
	})
	if err != nil {
		return 0, fmt.Errorf("create environment: %w", err)
	}
	return environmentID, nil
}

func (r *Repository) UpdateShop(ctx context.Context, shop monitoring.Shop, defaultEnvironmentID *int32) error {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin update shop transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	txq := r.queries.WithTx(tx)

	if err := txq.UpdateShop(ctx, queries.UpdateShopParams{
		Name:           shop.Name,
		Description:    shop.Description,
		GitUrl:         shop.GitURL,
		ID:             shop.ID,
		OrganizationID: shop.OrganizationID,
	}); err != nil {
		return fmt.Errorf("update shop: %w", err)
	}
	if defaultEnvironmentID != nil {
		if err := txq.SetShopDefaultEnvironment(ctx, queries.SetShopDefaultEnvironmentParams{
			DefaultEnvironmentID: defaultEnvironmentID,
			ID:                   shop.ID,
			OrganizationID:       shop.OrganizationID,
		}); err != nil {
			return fmt.Errorf("set default environment: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit update shop transaction: %w", err)
	}
	return nil
}

func (r *Repository) CountShopEnvironments(ctx context.Context, shopID int32) (int32, error) {
	count, err := r.queries.CountEnvironmentsInShop(ctx, shopID)
	if err != nil {
		return 0, fmt.Errorf("count environments in shop: %w", err)
	}
	return count, nil
}

func (r *Repository) DeleteShop(ctx context.Context, shopID int32, organizationID string) error {
	if err := r.queries.DeleteShop(ctx, queries.DeleteShopParams{ID: shopID, OrganizationID: organizationID}); err != nil {
		return fmt.Errorf("delete shop: %w", err)
	}
	return nil
}

func (r *Repository) UpdateEnvironment(ctx context.Context, environment monitoring.Environment) error {
	ignores, err := json.Marshal(environment.Ignores)
	if err != nil {
		return fmt.Errorf("encode environment ignores: %w", err)
	}
	if err := r.queries.UpdateEnvironment(ctx, queries.UpdateEnvironmentParams{
		Name:         environment.Name,
		Url:          environment.URL,
		ClientID:     environment.ClientID,
		ClientSecret: environment.EncryptedClientSecret,
		Ignores:      ignores,
		ShopID:       environment.ShopID,

		TaskGraceMinutes: environment.TaskGraceMinutes,
		ID:               environment.ID,
	}); err != nil {
		return fmt.Errorf("update environment: %w", err)
	}
	return nil
}

func (r *Repository) DeleteEnvironment(ctx context.Context, environmentID int32) error {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin delete environment transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	txq := r.queries.WithTx(tx)
	if err := txq.ReassignShopDefaultEnvironment(ctx, environmentID); err != nil {
		return fmt.Errorf("reassign shop default environment: %w", err)
	}
	// notification_preference / user_notification reference the environment by a
	// text scope_id / link param, not a foreign key, so they are not cascaded by
	// the environment delete; clean them up explicitly.
	envIDStr := strconv.Itoa(int(environmentID))
	if err := txq.DeleteEnvironmentNotificationPreferences(ctx, envIDStr); err != nil {
		return fmt.Errorf("delete environment notification preferences: %w", err)
	}
	if err := txq.DeleteEnvironmentDestinationNotificationPreferences(ctx, envIDStr); err != nil {
		return fmt.Errorf("delete environment destination preferences: %w", err)
	}
	if err := txq.DeleteEnvironmentNotifications(ctx, envIDStr); err != nil {
		return fmt.Errorf("delete environment notifications: %w", err)
	}
	if err := txq.DeleteEnvironment(ctx, environmentID); err != nil {
		return fmt.Errorf("delete environment: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete environment transaction: %w", err)
	}
	return nil
}

func (r *Repository) ListDeploymentIDs(ctx context.Context, environmentID int32) ([]int32, error) {
	rows, err := r.queries.ListDeployments(ctx, queries.ListDeploymentsParams{
		EnvironmentID: environmentID,
		Limit:         1000,
		Offset:        0,
	})
	if err != nil {
		return nil, fmt.Errorf("list deployments: %w", err)
	}
	ids := make([]int32, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, nil
}

func (r *Repository) UpdateSitespeedSettings(ctx context.Context, environmentID int32, enabled bool, urls []string) error {
	urlsJSON, err := json.Marshal(urls)
	if err != nil {
		return fmt.Errorf("encode sitespeed urls: %w", err)
	}
	if err := r.queries.UpdateEnvironmentSitespeedSettings(ctx, queries.UpdateEnvironmentSitespeedSettingsParams{
		SitespeedEnabled: enabled,
		SitespeedUrls:    urlsJSON,
		ID:               environmentID,
	}); err != nil {
		return fmt.Errorf("update environment sitespeed settings: %w", err)
	}
	return nil
}

func (r *Repository) SubscribeEnvironment(ctx context.Context, userID string, environmentID int32) error {
	if err := r.queries.SubscribeEnvironment(ctx, queries.SubscribeEnvironmentParams{
		UserID:  userID,
		ScopeID: strconv.Itoa(int(environmentID)),
	}); err != nil {
		return fmt.Errorf("subscribe environment preference: %w", err)
	}
	return nil
}

func (r *Repository) UnsubscribeEnvironment(ctx context.Context, userID string, environmentID int32) error {
	if err := r.queries.UnsubscribeEnvironment(ctx, queries.UnsubscribeEnvironmentParams{
		UserID:  userID,
		ScopeID: strconv.Itoa(int(environmentID)),
	}); err != nil {
		return fmt.Errorf("unsubscribe environment preference: %w", err)
	}
	return nil
}

func (r *Repository) IsEnvironmentSubscribed(ctx context.Context, userID string, environmentID int32) (bool, error) {
	subscribed, err := r.queries.IsEnvironmentSubscribed(ctx, queries.IsEnvironmentSubscribedParams{
		UserID:  userID,
		ScopeID: strconv.Itoa(int(environmentID)),
	})
	if err != nil {
		return false, fmt.Errorf("check environment subscription: %w", err)
	}
	return subscribed, nil
}

// AcknowledgeAccountEvent marks one account finding as reviewed. It reports
// false when no open row matched: either the event belongs to a different
// environment, or someone already reviewed it.
func (r *Repository) AcknowledgeAccountEvent(ctx context.Context, environmentID int32, eventID int64, revision int32, userID string, note *string) error {
	rows, err := r.queries.AcknowledgeEnvironmentAccountEvent(ctx, queries.AcknowledgeEnvironmentAccountEventParams{
		ID:              eventID,
		EnvironmentID:   environmentID,
		AcknowledgedBy:  &userID,
		AcknowledgeNote: note,
		Revision:        revision,
	})
	if err != nil {
		return fmt.Errorf("acknowledge account event: %w", err)
	}
	if rows > 0 {
		return nil
	}

	// Nothing matched. Read the row back to say which of the three reasons it
	// was: the reviewer needs to know whether to look again or whether somebody
	// else already handled it.
	row, err := r.queries.GetEnvironmentAccountEvent(ctx, queries.GetEnvironmentAccountEventParams{
		ID:            eventID,
		EnvironmentID: environmentID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return monitoring.ErrAccountEventNotFound
		}
		return fmt.Errorf("read account event after failed acknowledgement: %w", err)
	}
	if row.AcknowledgedAt.Valid {
		return monitoring.ErrAccountEventAlreadyAcknowledged
	}
	return monitoring.ErrAccountEventChanged
}

// AcknowledgeAccountEvents marks several findings as reviewed in one
// transaction and returns how many matched. One statement per finding: sqlc
// cannot type the two-array unnest form that would pair ids with revisions.
func (r *Repository) AcknowledgeAccountEvents(ctx context.Context, environmentID int32, events []monitoring.ReviewedAccountEvent, userID string, note *string) (int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := r.queries.WithTx(tx)

	// A fixed order keeps two reviewers confirming overlapping selections from
	// deadlocking on each other's row locks.
	ordered := slices.SortedFunc(slices.Values(events), func(a, b monitoring.ReviewedAccountEvent) int {
		return cmp.Compare(a.ID, b.ID)
	})

	acknowledged := 0
	for _, event := range ordered {
		rows, err := q.AcknowledgeEnvironmentAccountEvent(ctx, queries.AcknowledgeEnvironmentAccountEventParams{
			ID:              event.ID,
			EnvironmentID:   environmentID,
			AcknowledgedBy:  &userID,
			AcknowledgeNote: note,
			Revision:        event.Revision,
		})
		if err != nil {
			return 0, fmt.Errorf("acknowledge account event %d: %w", event.ID, err)
		}
		acknowledged += int(rows)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit transaction: %w", err)
	}
	return acknowledged, nil
}

// SetAccountMonitoring flips the per-environment switch.
//
// Disabling also acknowledges the open findings: the scrape stops emitting
// their checks, but leaving the rows open would keep them in the history as
// unreviewed forever with no tab left to clear them from. Re-enabling clears
// the baseline so the next scrape seeds again — otherwise everything that
// changed while monitoring was off would arrive at once as new findings.
//
// Both only happen on an actual transition. Resetting the baseline on every
// save would be dangerous: saving an unchanged form would fold an
// administrator added since the last scrape into the new baseline, and that
// account would never be reported.
func (r *Repository) SetAccountMonitoring(ctx context.Context, environmentID int32, enabled bool, userID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := r.queries.WithTx(tx)

	// Read the current value in the same transaction, so a concurrent save
	// cannot make this decide on a stale state.
	previous, err := q.GetEnvironmentAccountMonitoring(ctx, environmentID)
	if err != nil {
		return fmt.Errorf("get account monitoring: %w", err)
	}
	if previous == enabled {
		return nil
	}

	if err := q.UpdateEnvironmentAccountMonitoring(ctx, queries.UpdateEnvironmentAccountMonitoringParams{
		AccountMonitoringEnabled: enabled,
		ID:                       environmentID,
	}); err != nil {
		return fmt.Errorf("update account monitoring: %w", err)
	}

	if enabled {
		if err := q.ResetEnvironmentAccountBaseline(ctx, environmentID); err != nil {
			return fmt.Errorf("reset account baseline: %w", err)
		}
	} else {
		note := "account monitoring disabled"
		if err := q.AcknowledgeAllEnvironmentAccountEvents(ctx, queries.AcknowledgeAllEnvironmentAccountEventsParams{
			EnvironmentID:   environmentID,
			AcknowledgedBy:  &userID,
			AcknowledgeNote: &note,
		}); err != nil {
			return fmt.Errorf("acknowledge open account findings: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}
