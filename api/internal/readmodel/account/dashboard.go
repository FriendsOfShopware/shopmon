package account

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/friendsofshopware/shopmon/api/internal/api"
	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/version"
)

const (
	dashboardHistoryDays  = 30
	dashboardMaxAttention = 8
	dashboardMaxAdvisory  = 8

	statusYellow = "yellow"
	statusRed    = "red"
)

// Dashboard returns the cross-shop widgets of the active organization. A
// dashboardID limits them to the shops of that saved dashboard.
func (s *Service) Dashboard(ctx context.Context, userID string, activeOrgID, dashboardID *string) (api.AccountDashboard, error) {
	result := api.AccountDashboard{
		Attention:     []api.DashboardAttentionItem{},
		Advisories:    []api.DashboardAdvisory{},
		StatusHistory: []api.DashboardStatusDay{},
	}
	if activeOrgID == nil {
		return result, nil
	}
	orgID := *activeOrgID

	attention, err := s.queries.ListDashboardAttention(ctx, queries.ListDashboardAttentionParams{
		UserID: userID, OrganizationID: orgID, DashboardID: dashboardID, MaxRows: dashboardMaxAttention,
	})
	if err != nil {
		return result, fmt.Errorf("list dashboard attention: %w", err)
	}
	for _, row := range attention {
		item := api.DashboardAttentionItem{
			Kind: row.Kind, CheckId: row.CheckID, Level: statusYellow, Message: row.Message,
			Params: map[string]any{}, EnvironmentIds: toInts(row.EnvironmentIds),
		}
		if row.IsRed {
			item.Level = statusRed
		}
		if row.MessageKey != "" {
			item.MessageKey = &row.MessageKey
		}
		if err := json.Unmarshal(row.Params, &item.Params); err != nil {
			return result, fmt.Errorf("decode check %s params: %w", row.CheckID, err)
		}
		result.Attention = append(result.Attention, item)
		result.AttentionTotal = int(row.Total)
	}

	advisories, err := s.queries.ListDashboardAdvisories(ctx, queries.ListDashboardAdvisoriesParams{
		UserID: userID, OrganizationID: orgID, DashboardID: dashboardID, MaxRows: dashboardMaxAdvisory,
	})
	if err != nil {
		return result, fmt.Errorf("list dashboard advisories: %w", err)
	}
	for _, row := range advisories {
		item := api.DashboardAdvisory{
			Id: row.AdvisoryID, Title: row.Title, Cve: row.Cve, EnvironmentIds: toInts(row.EnvironmentIds),
		}
		if row.Severity != "" {
			item.Severity = &row.Severity
		}
		result.Advisories = append(result.Advisories, item)
		result.AdvisoriesTotal = int(row.Total)
	}

	if result.ExtensionUpdates, err = s.countExtensionUpdates(ctx, userID, orgID, dashboardID); err != nil {
		return result, err
	}
	if result.StatusHistory, err = s.statusHistory(ctx, userID, orgID, dashboardID, time.Now().UTC()); err != nil {
		return result, err
	}
	return result, nil
}

func (s *Service) countExtensionUpdates(ctx context.Context, userID, orgID string, dashboardID *string) (int, error) {
	rows, err := s.queries.ListDashboardExtensionVersions(ctx, queries.ListDashboardExtensionVersionsParams{
		UserID: userID, OrganizationID: orgID, DashboardID: dashboardID,
	})
	if err != nil {
		return 0, fmt.Errorf("list dashboard extension versions: %w", err)
	}
	outdated := make(map[string]struct{})
	for _, row := range rows {
		if version.IsNewer(row.Version, row.LatestVersion) {
			outdated[row.Name] = struct{}{}
		}
	}
	return len(outdated), nil
}

func (s *Service) statusHistory(ctx context.Context, userID, orgID string, dashboardID *string, now time.Time) ([]api.DashboardStatusDay, error) {
	environments, err := s.queries.ListDashboardEnvironments(ctx, queries.ListDashboardEnvironmentsParams{
		UserID: userID, OrganizationID: orgID, DashboardID: dashboardID,
	})
	if err != nil {
		return nil, fmt.Errorf("list dashboard environments: %w", err)
	}
	events, err := s.queries.ListDashboardStatusEvents(ctx, queries.ListDashboardStatusEventsParams{
		UserID: userID, OrganizationID: orgID, DashboardID: dashboardID,
		Since: pgtype.Timestamp{Time: historyStart(now), Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("list dashboard status events: %w", err)
	}
	return buildStatusHistory(environments, events, now), nil
}

func historyStart(now time.Time) time.Time {
	return now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-dashboardHistoryDays)
}

// buildStatusHistory rebuilds each day's worst status from the recorded
// transitions. Only changes are stored, so the status before a transition is
// its old status, and an environment without any kept its current one. events
// must be ordered by environment and time.
func buildStatusHistory(environments []queries.ListDashboardEnvironmentsRow, events []queries.ListDashboardStatusEventsRow, now time.Time) []api.DashboardStatusDay {
	start := historyStart(now)
	days := make([]api.DashboardStatusDay, dashboardHistoryDays)
	for i := range days {
		days[i].Date = start.AddDate(0, 0, i).Format(time.DateOnly)
	}

	byEnvironment := make(map[int32][]queries.ListDashboardStatusEventsRow)
	for _, event := range events {
		byEnvironment[event.EnvironmentID] = append(byEnvironment[event.EnvironmentID], event)
	}

	for _, environment := range environments {
		pending := byEnvironment[environment.ID]
		current := environment.Status
		if len(pending) > 0 {
			current = pending[0].OldStatus
		}
		for i := range days {
			dayEnd := start.AddDate(0, 0, i+1)
			worst := current
			for len(pending) > 0 && pending[0].CreatedAt.Time.Before(dayEnd) {
				current = pending[0].NewStatus
				worst = worseStatus(worst, current)
				pending = pending[1:]
			}
			if !environment.CreatedAt.Time.Before(dayEnd) {
				continue // not monitored yet
			}
			switch worst {
			case statusRed:
				days[i].Red++
			case statusYellow:
				days[i].Yellow++
			default:
				days[i].Green++
			}
		}
	}
	return days
}

func worseStatus(a, b string) string {
	if a == statusRed || b == statusRed {
		return statusRed
	}
	if a == statusYellow || b == statusYellow {
		return statusYellow
	}
	return a
}

func toInts(values []int32) []int {
	out := make([]int, len(values))
	for i, value := range values {
		out[i] = int(value)
	}
	return out
}
