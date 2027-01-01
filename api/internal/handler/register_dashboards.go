package handler

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

func registerDashboards(api huma.API, h *Handler) {
	const listPath = "/organizations/{orgId}/dashboards"
	const itemPath = listPath + "/{dashboardId}"
	tags := []string{"Dashboards"}

	huma.Register(api, huma.Operation{
		OperationID: "listDashboards",
		Method:      http.MethodGet,
		Path:        listPath,
		Summary:     "List the organization's dashboards, the default one first",
		Tags:        tags,
		Errors:      []int{401, 403},
	}, h.ListDashboards)
	huma.Register(api, huma.Operation{
		OperationID:   "createDashboard",
		Method:        http.MethodPost,
		Path:          listPath,
		Summary:       "Create a dashboard",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
		Errors:        []int{400, 401, 403, 404},
	}, h.CreateDashboard)
	huma.Register(api, huma.Operation{
		OperationID:   "updateDashboard",
		Method:        http.MethodPut,
		Path:          itemPath,
		Summary:       "Update a dashboard",
		Description:   "Of the dashboard \"default\" only the widgets can change; it always covers every shop.",
		Tags:          tags,
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{400, 401, 403, 404},
	}, h.UpdateDashboard)
	huma.Register(api, huma.Operation{
		OperationID:   "deleteDashboard",
		Method:        http.MethodDelete,
		Path:          itemPath,
		Summary:       "Delete a dashboard",
		Description:   "Deleting the dashboard \"default\" restores its original layout.",
		Tags:          tags,
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{401, 403, 404},
	}, h.DeleteDashboard)
}
