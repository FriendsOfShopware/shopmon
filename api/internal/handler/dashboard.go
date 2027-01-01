package handler

import (
	"context"
	"errors"
	"log/slog"
	"math"

	"github.com/danielgtaylor/huma/v2"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/dashboard"
	"github.com/friendsofshopware/shopmon/api/internal/httputil"
	"github.com/friendsofshopware/shopmon/api/internal/organization"
)

type listDashboardsInput struct {
	OrgID api.OrgId `path:"orgId"`
}

type listDashboardsOutput struct {
	Body api.DashboardList
}

func (h *Handler) ListDashboards(ctx context.Context, input *listDashboardsInput) (*listDashboardsOutput, error) {
	user, err := h.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	status, err := h.dashboards.List(ctx, user.ID, input.OrgID)
	if err != nil {
		return nil, h.dashboardError(ctx, err)
	}
	result := api.DashboardList{CanManage: status.CanManage, Dashboards: make([]api.Dashboard, 0, len(status.Dashboards))}
	for _, item := range status.Dashboards {
		out := api.Dashboard{
			Id: item.ID, Name: item.Name, AllShops: item.AllShops,
			ShopIds: make([]int, len(item.ShopIDs)), Widgets: make([]api.DashboardWidget, len(item.Widgets)),
		}
		for i, id := range item.ShopIDs {
			out.ShopIds[i] = int(id)
		}
		for i, widget := range item.Widgets {
			out.Widgets[i] = api.DashboardWidget(widget)
		}
		result.Dashboards = append(result.Dashboards, out)
	}
	return &listDashboardsOutput{Body: result}, nil
}

type createDashboardInput struct {
	OrgID api.OrgId `path:"orgId"`
	Body  api.SaveDashboardRequest
}

type createDashboardOutput struct {
	Body api.CreateDashboardResponse
}

func (h *Handler) CreateDashboard(ctx context.Context, input *createDashboardInput) (*createDashboardOutput, error) {
	user, err := h.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	item, err := dashboardFromRequest("", input.Body)
	if err != nil {
		return nil, h.dashboardError(ctx, err)
	}
	id, err := h.dashboards.Create(ctx, user.ID, input.OrgID, item)
	if err != nil {
		return nil, h.dashboardError(ctx, err)
	}
	return &createDashboardOutput{Body: api.CreateDashboardResponse{Id: id}}, nil
}

type updateDashboardInput struct {
	OrgID       api.OrgId `path:"orgId"`
	DashboardID string    `path:"dashboardId"`
	Body        api.SaveDashboardRequest
}

func (h *Handler) UpdateDashboard(ctx context.Context, input *updateDashboardInput) (*struct{}, error) {
	user, err := h.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	item, err := dashboardFromRequest(input.DashboardID, input.Body)
	if err != nil {
		return nil, h.dashboardError(ctx, err)
	}
	if err := h.dashboards.Update(ctx, user.ID, input.OrgID, item); err != nil {
		return nil, h.dashboardError(ctx, err)
	}
	return nil, nil
}

type deleteDashboardInput struct {
	OrgID       api.OrgId `path:"orgId"`
	DashboardID string    `path:"dashboardId"`
}

func (h *Handler) DeleteDashboard(ctx context.Context, input *deleteDashboardInput) (*struct{}, error) {
	user, err := h.requireUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.dashboards.Delete(ctx, user.ID, input.OrgID, input.DashboardID); err != nil {
		return nil, h.dashboardError(ctx, err)
	}
	return nil, nil
}

func dashboardFromRequest(id string, request api.SaveDashboardRequest) (dashboard.Dashboard, error) {
	item := dashboard.Dashboard{
		ID: id, Name: request.Name, AllShops: request.AllShops,
		ShopIDs: make([]int32, len(request.ShopIds)), Widgets: make([]dashboard.Widget, len(request.Widgets)),
	}
	for i, shopID := range request.ShopIds {
		if shopID < 1 || shopID > math.MaxInt32 {
			return item, dashboard.ErrShopNotFound
		}
		item.ShopIDs[i] = int32(shopID)
	}
	for i, widget := range request.Widgets {
		item.Widgets[i] = dashboard.Widget(widget)
	}
	return item, nil
}

func (h *Handler) dashboardError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, organization.ErrMembershipNotFound):
		return huma.Error403Forbidden(httputil.MsgForbidden)
	case errors.Is(err, organization.ErrRoleNotAllowed):
		return huma.Error403Forbidden(errManagerRequired)
	case errors.Is(err, dashboard.ErrNotFound):
		return huma.Error404NotFound(dashboard.ErrNotFound.Error())
	case errors.Is(err, dashboard.ErrShopNotFound):
		return huma.Error404NotFound(dashboard.ErrShopNotFound.Error())
	}
	for _, invalid := range []error{dashboard.ErrInvalidName, dashboard.ErrInvalidWidgets, dashboard.ErrNoShops, dashboard.ErrTooMany} {
		if errors.Is(err, invalid) {
			return huma.Error400BadRequest(invalid.Error())
		}
	}
	slog.ErrorContext(ctx, "dashboard operation failed", "error", err)
	return huma.Error500InternalServerError("dashboard operation failed")
}
