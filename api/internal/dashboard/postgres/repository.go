// Package postgres stores dashboards in PostgreSQL.
package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/friendsofshopware/shopmon/api/internal/dashboard"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
)

type Repository struct {
	pool    *pgxpool.Pool
	queries *queries.Queries
}

var _ dashboard.Repository = (*Repository)(nil)

func NewRepository(pool *pgxpool.Pool, q *queries.Queries) *Repository {
	return &Repository{pool: pool, queries: q}
}

func (r *Repository) List(ctx context.Context, organizationID string) ([]dashboard.Dashboard, error) {
	rows, err := r.queries.ListDashboards(ctx, organizationID)
	if err != nil {
		return nil, fmt.Errorf("query dashboards: %w", err)
	}
	result := make([]dashboard.Dashboard, 0, len(rows))
	for _, row := range rows {
		item := dashboard.Dashboard{ID: row.ID, Name: row.Name, AllShops: row.AllShops, ShopIDs: row.ShopIds}
		if row.IsDefault {
			item.ID = dashboard.DefaultID
		}
		if err := json.Unmarshal(row.Widgets, &item.Widgets); err != nil {
			return nil, fmt.Errorf("decode widgets of dashboard %s: %w", row.ID, err)
		}
		result = append(result, item)
	}
	return result, nil
}

func (r *Repository) Create(ctx context.Context, organizationID string, item dashboard.Dashboard) error {
	widgets, err := json.Marshal(item.Widgets)
	if err != nil {
		return fmt.Errorf("encode widgets: %w", err)
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.queries.WithTx(tx)
		if err := q.InsertDashboard(ctx, queries.InsertDashboardParams{
			ID: item.ID, OrganizationID: organizationID, Name: item.Name, AllShops: item.AllShops, Widgets: widgets,
		}); err != nil {
			return fmt.Errorf("insert dashboard: %w", err)
		}
		return addShops(ctx, q, organizationID, item)
	})
}

func (r *Repository) Update(ctx context.Context, organizationID string, item dashboard.Dashboard) error {
	widgets, err := json.Marshal(item.Widgets)
	if err != nil {
		return fmt.Errorf("encode widgets: %w", err)
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.queries.WithTx(tx)
		count, err := q.UpdateDashboard(ctx, queries.UpdateDashboardParams{
			ID: item.ID, OrganizationID: organizationID, Name: item.Name, AllShops: item.AllShops, Widgets: widgets,
		})
		if err != nil {
			return fmt.Errorf("update dashboard: %w", err)
		}
		if count == 0 {
			return dashboard.ErrNotFound
		}
		if err := q.ClearDashboardShops(ctx, item.ID); err != nil {
			return fmt.Errorf("clear dashboard shops: %w", err)
		}
		return addShops(ctx, q, organizationID, item)
	})
}

func addShops(ctx context.Context, q *queries.Queries, organizationID string, item dashboard.Dashboard) error {
	if item.AllShops {
		return nil
	}
	count, err := q.AddDashboardShops(ctx, queries.AddDashboardShopsParams{
		DashboardID: item.ID, OrganizationID: organizationID, ShopIds: item.ShopIDs,
	})
	if err != nil {
		return fmt.Errorf("add dashboard shops: %w", err)
	}
	if count != int64(len(item.ShopIDs)) {
		return dashboard.ErrShopNotFound
	}
	return nil
}

func (r *Repository) Delete(ctx context.Context, organizationID, id string) error {
	count, err := r.queries.DeleteDashboard(ctx, queries.DeleteDashboardParams{ID: id, OrganizationID: organizationID})
	if err != nil {
		return fmt.Errorf("delete dashboard: %w", err)
	}
	if count == 0 {
		return dashboard.ErrNotFound
	}
	return nil
}

func (r *Repository) SaveDefault(ctx context.Context, organizationID, rowID string, widgets []dashboard.Widget) error {
	encoded, err := json.Marshal(widgets)
	if err != nil {
		return fmt.Errorf("encode widgets: %w", err)
	}
	return r.queries.UpsertDefaultDashboard(ctx, queries.UpsertDefaultDashboardParams{
		ID: rowID, OrganizationID: organizationID, Widgets: encoded,
	})
}

func (r *Repository) ResetDefault(ctx context.Context, organizationID string) error {
	return r.queries.DeleteDefaultDashboard(ctx, organizationID)
}
