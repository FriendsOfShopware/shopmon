// Package dashboard manages the dashboards an organization saved: which shops
// they cover and which widgets they show, in which order and width.
package dashboard

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/friendsofshopware/shopmon/api/internal/organization"
)

// DefaultID addresses the built-in dashboard. It always covers every shop and
// exists without a stored row until its layout is changed.
const DefaultID = "default"

const (
	maxNameLength = 60
	maxDashboards = 50
)

var (
	ErrNotFound       = errors.New("dashboard not found")
	ErrInvalidName    = errors.New("dashboard name must contain between 1 and 60 characters")
	ErrInvalidWidgets = errors.New("dashboard needs at least one widget, and each only once")
	ErrShopNotFound   = errors.New("shop not found")
	ErrNoShops        = errors.New("dashboard needs at least one shop")
	ErrTooMany        = errors.New("an organization can have at most 50 dashboards")
)

var managerRoles = []organization.Role{organization.RoleOwner, organization.RoleAdmin}

var (
	widgetTypes = []string{
		"status", "extensionUpdates", "attention", "advisories", "statusHistory",
		"shopwareVersions", "phpVersions", "recentChanges", "shops",
	}
	widgetWidths = []string{"third", "half", "twoThirds", "full"}
)

type Widget struct {
	Type  string `json:"type"`
	Width string `json:"width"`
}

type Dashboard struct {
	ID       string
	Name     string
	AllShops bool
	ShopIDs  []int32
	Widgets  []Widget
}

type Status struct {
	CanManage  bool
	Dashboards []Dashboard
}

type Repository interface {
	// List returns the stored dashboards, the default one (if any) first.
	List(ctx context.Context, organizationID string) ([]Dashboard, error)
	Create(ctx context.Context, organizationID string, dashboard Dashboard) error
	Update(ctx context.Context, organizationID string, dashboard Dashboard) error
	Delete(ctx context.Context, organizationID, id string) error
	SaveDefault(ctx context.Context, organizationID, rowID string, widgets []Widget) error
	ResetDefault(ctx context.Context, organizationID string) error
}

type Authorizer interface {
	Membership(context.Context, string, string) (organization.Role, error)
	RequireRole(context.Context, string, string, ...organization.Role) (organization.Role, error)
}

type Service struct {
	repository Repository
	authorizer Authorizer
}

func NewService(repository Repository, authorizer Authorizer) *Service {
	return &Service{repository: repository, authorizer: authorizer}
}

// DefaultWidgets is the layout of a dashboard nobody changed.
func DefaultWidgets() []Widget {
	return []Widget{
		{Type: "status", Width: "full"},
		{Type: "extensionUpdates", Width: "full"},
		{Type: "attention", Width: "half"},
		{Type: "advisories", Width: "half"},
		{Type: "statusHistory", Width: "twoThirds"},
		{Type: "shopwareVersions", Width: "third"},
		{Type: "recentChanges", Width: "full"},
		{Type: "shops", Width: "full"},
	}
}

func (s *Service) List(ctx context.Context, userID, organizationID string) (Status, error) {
	role, err := s.authorizer.Membership(ctx, userID, organizationID)
	if err != nil {
		return Status{}, err
	}
	dashboards, err := s.repository.List(ctx, organizationID)
	if err != nil {
		return Status{}, fmt.Errorf("list dashboards: %w", err)
	}
	if len(dashboards) == 0 || dashboards[0].ID != DefaultID {
		dashboards = slices.Insert(dashboards, 0, Dashboard{ID: DefaultID, AllShops: true, Widgets: DefaultWidgets()})
	}
	return Status{CanManage: slices.Contains(managerRoles, role), Dashboards: dashboards}, nil
}

func (s *Service) Create(ctx context.Context, userID, organizationID string, dashboard Dashboard) (string, error) {
	if err := s.requireManager(ctx, userID, organizationID); err != nil {
		return "", err
	}
	if err := normalize(&dashboard); err != nil {
		return "", err
	}
	existing, err := s.repository.List(ctx, organizationID)
	if err != nil {
		return "", fmt.Errorf("count dashboards: %w", err)
	}
	if len(existing) >= maxDashboards {
		return "", ErrTooMany
	}
	dashboard.ID = uuid.NewString()
	if err := s.repository.Create(ctx, organizationID, dashboard); err != nil {
		return "", fmt.Errorf("create dashboard: %w", err)
	}
	return dashboard.ID, nil
}

// Update replaces a dashboard. Only the widgets of the default one can change.
func (s *Service) Update(ctx context.Context, userID, organizationID string, dashboard Dashboard) error {
	if err := s.requireManager(ctx, userID, organizationID); err != nil {
		return err
	}
	if dashboard.ID == DefaultID {
		if err := validateWidgets(dashboard.Widgets); err != nil {
			return err
		}
		if err := s.repository.SaveDefault(ctx, organizationID, uuid.NewString(), dashboard.Widgets); err != nil {
			return fmt.Errorf("save default dashboard: %w", err)
		}
		return nil
	}
	if err := normalize(&dashboard); err != nil {
		return err
	}
	if err := s.repository.Update(ctx, organizationID, dashboard); err != nil {
		return fmt.Errorf("update dashboard: %w", err)
	}
	return nil
}

// Delete removes a dashboard. The default one goes back to its original layout.
func (s *Service) Delete(ctx context.Context, userID, organizationID, id string) error {
	if err := s.requireManager(ctx, userID, organizationID); err != nil {
		return err
	}
	var err error
	if id == DefaultID {
		err = s.repository.ResetDefault(ctx, organizationID)
	} else {
		err = s.repository.Delete(ctx, organizationID, id)
	}
	if err != nil {
		return fmt.Errorf("delete dashboard: %w", err)
	}
	return nil
}

func (s *Service) requireManager(ctx context.Context, userID, organizationID string) error {
	_, err := s.authorizer.RequireRole(ctx, userID, organizationID, managerRoles...)
	return err
}

func normalize(dashboard *Dashboard) error {
	dashboard.Name = strings.TrimSpace(dashboard.Name)
	if length := utf8.RuneCountInString(dashboard.Name); length < 1 || length > maxNameLength {
		return ErrInvalidName
	}
	if dashboard.AllShops {
		dashboard.ShopIDs = nil
	} else {
		slices.Sort(dashboard.ShopIDs)
		dashboard.ShopIDs = slices.Compact(dashboard.ShopIDs)
		if len(dashboard.ShopIDs) == 0 {
			return ErrNoShops
		}
	}
	return validateWidgets(dashboard.Widgets)
}

func validateWidgets(widgets []Widget) error {
	if len(widgets) == 0 {
		return ErrInvalidWidgets
	}
	seen := make(map[string]bool, len(widgets))
	for _, widget := range widgets {
		if seen[widget.Type] || !slices.Contains(widgetTypes, widget.Type) || !slices.Contains(widgetWidths, widget.Width) {
			return ErrInvalidWidgets
		}
		seen[widget.Type] = true
	}
	return nil
}
