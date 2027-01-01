package handler

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

func registerEnvironments(api huma.API, h *Handler) {
	huma.Register(api, huma.Operation{
		OperationID: "getOrganizationEnvironments",
		Method:      http.MethodGet,
		Path:        "/organizations/{orgId}/environments",
		Summary:     "Get all environments in an organization",
		Tags:        []string{"Environments"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden},
	}, h.GetOrganizationEnvironments)

	huma.Register(api, huma.Operation{
		OperationID:   "createEnvironment",
		Method:        http.MethodPost,
		Path:          "/environments",
		Summary:       "Create a new environment",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity},
	}, h.CreateEnvironment)

	huma.Register(api, huma.Operation{
		OperationID: "getEnvironment",
		Method:      http.MethodGet,
		Path:        "/environments/{environmentId}",
		Summary:     "Get full environment details",
		Tags:        []string{"Environments"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.GetEnvironment)

	huma.Register(api, huma.Operation{
		OperationID:   "updateEnvironment",
		Method:        http.MethodPatch,
		Path:          "/environments/{environmentId}",
		Summary:       "Update an environment",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity},
	}, h.UpdateEnvironment)

	huma.Register(api, huma.Operation{
		OperationID:   "deleteEnvironment",
		Method:        http.MethodDelete,
		Path:          "/environments/{environmentId}",
		Summary:       "Delete an environment",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.DeleteEnvironment)

	huma.Register(api, huma.Operation{
		OperationID:   "refreshEnvironment",
		Method:        http.MethodPost,
		Path:          "/environments/{environmentId}/refresh",
		Summary:       "Refresh environment data from Shopware API",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusAccepted,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.RefreshEnvironment)

	huma.Register(api, huma.Operation{
		OperationID:   "clearEnvironmentCache",
		Method:        http.MethodPost,
		Path:          "/environments/{environmentId}/clear-cache",
		Summary:       "Clear Shopware cache for the environment",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusBadGateway},
	}, h.ClearEnvironmentCache)

	huma.Register(api, huma.Operation{
		OperationID:   "rescheduleTask",
		Method:        http.MethodPost,
		Path:          "/environments/{environmentId}/tasks/{taskId}/reschedule",
		Summary:       "Reschedule a scheduled task",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusBadGateway},
	}, h.RescheduleTask)

	huma.Register(api, huma.Operation{
		OperationID:   "subscribeToEnvironment",
		Method:        http.MethodPost,
		Path:          "/environments/{environmentId}/subscribe",
		Summary:       "Subscribe to environment notifications",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.SubscribeToEnvironment)

	huma.Register(api, huma.Operation{
		OperationID:   "unsubscribeFromEnvironment",
		Method:        http.MethodDelete,
		Path:          "/environments/{environmentId}/subscribe",
		Summary:       "Unsubscribe from environment notifications",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.UnsubscribeFromEnvironment)

	huma.Register(api, huma.Operation{
		OperationID: "getEnvironmentStatusEvents",
		Method:      http.MethodGet,
		Path:        "/environments/{environmentId}/status-events",
		Summary:     "Get the status change history for an environment",
		Tags:        []string{"Environments"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.GetEnvironmentStatusEvents)

	huma.Register(api, huma.Operation{
		OperationID: "getEnvironmentUptimeHistory",
		Method:      http.MethodGet,
		Path:        "/environments/{environmentId}/uptime",
		Summary:     "Get the uptime history for an environment: 90 days, latency of the last 24 hours and incidents",
		Tags:        []string{"Environments"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.GetEnvironmentUptimeHistory)

	huma.Register(api, huma.Operation{
		OperationID:   "updateUptimeSettings",
		Method:        http.MethodPut,
		Path:          "/environments/{environmentId}/uptime-settings",
		Summary:       "Set the uptime check interval of an environment",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.UpdateUptimeSettings)

	huma.Register(api, huma.Operation{
		OperationID:   "createUptimeMaintenance",
		Method:        http.MethodPost,
		Path:          "/environments/{environmentId}/uptime-maintenance",
		Summary:       "Plan a maintenance window during which failed uptime checks do not count",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.CreateUptimeMaintenance)

	huma.Register(api, huma.Operation{
		OperationID:   "deleteUptimeMaintenance",
		Method:        http.MethodDelete,
		Path:          "/environments/{environmentId}/uptime-maintenance/{maintenanceId}",
		Summary:       "Remove a maintenance window",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.DeleteUptimeMaintenance)

	huma.Register(api, huma.Operation{
		OperationID: "getEnvironmentAccounts",
		Method:      http.MethodGet,
		Path:        "/environments/{environmentId}/accounts",
		Summary:     "Get account monitoring findings, history and posture hints",
		Tags:        []string{"Environments"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.GetEnvironmentAccounts)

	huma.Register(api, huma.Operation{
		OperationID:   "acknowledgeEnvironmentAccountEvent",
		Method:        http.MethodPost,
		Path:          "/environments/{environmentId}/account-events/{eventId}/acknowledge",
		Summary:       "Acknowledge an account monitoring finding",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusNoContent,
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusConflict},
	}, h.AcknowledgeEnvironmentAccountEvent)

	huma.Register(api, huma.Operation{
		OperationID: "acknowledgeEnvironmentAccountEvents",
		Method:      http.MethodPost,
		Path:        "/environments/{environmentId}/account-events/acknowledge",
		Summary:     "Acknowledge several account monitoring findings at once",
		Tags:        []string{"Environments"},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.AcknowledgeEnvironmentAccountEvents)

	huma.Register(api, huma.Operation{
		OperationID:   "updateAccountMonitoringSettings",
		Method:        http.MethodPut,
		Path:          "/environments/{environmentId}/account-monitoring",
		Summary:       "Enable or disable account monitoring for an environment",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.UpdateAccountMonitoringSettings)

	huma.Register(api, huma.Operation{
		OperationID: "getEnvironmentLogFiles",
		Method:      http.MethodGet,
		Path:        "/environments/{environmentId}/logs",
		Summary:     "List the shop's log files (owners and admins)",
		Tags:        []string{"Environments"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusBadGateway},
	}, h.GetEnvironmentLogFiles)

	huma.Register(api, huma.Operation{
		OperationID: "getEnvironmentLogEntries",
		Method:      http.MethodGet,
		Path:        "/environments/{environmentId}/logs/entries",
		Summary:     "Read a page of a shop log file, newest line first (owners and admins)",
		Tags:        []string{"Environments"},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusBadGateway},
	}, h.GetEnvironmentLogEntries)

	huma.Register(api, huma.Operation{
		OperationID: "getEnvironmentChangelogs",
		Method:      http.MethodGet,
		Path:        "/environments/{environmentId}/changelogs",
		Summary:     "List recorded changelog entries for an environment",
		Tags:        []string{"Environments"},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, h.GetEnvironmentChangelogs)

	huma.Register(api, huma.Operation{
		OperationID:   "updateSitespeedSettings",
		Method:        http.MethodPut,
		Path:          "/environments/{environmentId}/sitespeed-settings",
		Summary:       "Update sitespeed settings for an environment",
		Tags:          []string{"Environments"},
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity},
	}, h.UpdateSitespeedSettings)
}
