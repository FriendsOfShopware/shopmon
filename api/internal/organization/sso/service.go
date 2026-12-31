package sso

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/organization"
	"github.com/google/uuid"
)

var (
	ErrInvalidConfiguration = errors.New("invalid SSO provider configuration")
	ErrIssuerRequired       = errors.New("issuer is required")
	ErrInvalidIssuer        = errors.New("invalid issuer URL")
	ErrDiscoveryFailed      = errors.New("OIDC discovery failed")
	ErrProviderNotFound     = errors.New("SSO provider not found")
	ErrInvalidDomain        = errors.New("invalid domain")
	ErrPublicEmailDomain    = errors.New("public email domains cannot be used for SSO")
	ErrDomainTaken          = errors.New("domain is already verified by another SSO provider")
	ErrDomainNotVerified    = errors.New("domain verification record not found")
	ErrDomainLookupFailed   = errors.New("domain verification lookup failed")
)

// VerificationRecordPrefix is prepended to a provider's domain to form the
// DNS name that must hold its TXT verification record.
const VerificationRecordPrefix = "_shopmon-verification."

// verificationValuePrefix starts the TXT value that proves domain control.
const verificationValuePrefix = "shopmon-verification="

// publicEmailDomains are shared mailbox providers. Nobody can own them for an
// organization, so they are refused even before DNS verification.
var publicEmailDomains = map[string]struct{}{
	"gmail.com": {}, "googlemail.com": {}, "outlook.com": {}, "hotmail.com": {}, "live.com": {},
	"msn.com": {}, "yahoo.com": {}, "ymail.com": {}, "icloud.com": {}, "me.com": {}, "mac.com": {},
	"aol.com": {}, "gmx.de": {}, "gmx.net": {}, "gmx.at": {}, "gmx.ch": {}, "web.de": {},
	"t-online.de": {}, "freenet.de": {}, "posteo.de": {}, "mailbox.org": {}, "proton.me": {},
	"protonmail.com": {}, "pm.me": {}, "tutanota.com": {}, "tuta.io": {}, "zoho.com": {},
	"yandex.com": {}, "yandex.ru": {}, "mail.ru": {}, "mail.com": {}, "qq.com": {}, "163.com": {},
}

// NormalizeDomain lower-cases and validates an email domain for SSO. It
// rejects anything that is not a plain multi-label hostname and refuses shared
// public mailbox providers.
func NormalizeDomain(raw string) (string, error) {
	domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if domain == "" || len(domain) > 253 {
		return "", ErrInvalidDomain
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return "", ErrInvalidDomain
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", ErrInvalidDomain
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return "", ErrInvalidDomain
			}
		}
	}
	if _, public := publicEmailDomains[domain]; public {
		return "", ErrPublicEmailDomain
	}
	return domain, nil
}

// EmailDomain returns the lower-cased domain part of an email address, or ""
// when the address has no domain.
func EmailDomain(email string) string {
	at := strings.LastIndex(email, "@")
	if at < 0 || at == len(email)-1 {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(email[at+1:])), ".")
}

// ValidationError identifies a tenant-supplied OIDC endpoint that cannot be
// stored safely. Cause is suitable for returning in a validation response.
type ValidationError struct {
	Cause error
}

func (e *ValidationError) Error() string {
	return "invalid OIDC endpoint: " + e.Cause.Error()
}

func (e *ValidationError) Unwrap() error {
	return ErrInvalidConfiguration
}

type ProviderConfiguration struct {
	AuthorizationEndpoint string  `json:"authorizationEndpoint"`
	TokenEndpoint         string  `json:"tokenEndpoint"`
	JWKSEndpoint          string  `json:"jwksEndpoint"`
	ClientID              string  `json:"clientId"`
	ClientSecret          *string `json:"clientSecret,omitempty"`
}

type Provider struct {
	ID                      string
	Issuer                  string
	Domain                  string
	OrganizationID          *string
	Configuration           ProviderConfiguration
	DomainVerificationToken string
	DomainVerifiedAt        *time.Time
}

// DomainVerified reports whether the organization proved control of the
// provider's email domain. Unverified providers must never sign anyone in.
func (p Provider) DomainVerified() bool {
	return p.DomainVerifiedAt != nil
}

// VerificationRecordName is the DNS name that must hold the TXT record.
func (p Provider) VerificationRecordName() string {
	return VerificationRecordPrefix + p.Domain
}

// VerificationRecordValue is the TXT value that proves domain control.
func (p Provider) VerificationRecordValue() string {
	return verificationValuePrefix + p.DomainVerificationToken
}

type Discovery struct {
	Issuer                string
	AuthorizationEndpoint string
	TokenEndpoint         string
	JWKSEndpoint          string
	UserInfoEndpoint      string
	Scopes                []string
}

type Repository interface {
	List(ctx context.Context, organizationID string) ([]Provider, error)
	Create(ctx context.Context, id, organizationID, providerID, issuer, domain, verificationToken string, configuration ProviderConfiguration) error
	// Update changes the provider. When the domain changes, its verification is
	// dropped and newVerificationToken replaces the old token.
	Update(ctx context.Context, organizationID, providerID, issuer, domain, newVerificationToken string, configuration ProviderConfiguration) error
	// MarkDomainVerified records that domain was proven for the provider. It
	// returns ErrProviderNotFound when the provider no longer has that domain,
	// and ErrDomainTaken when another provider already verified it.
	MarkDomainVerified(ctx context.Context, organizationID, providerID, domain string) error
	// DomainVerifiedByOther reports whether a provider other than providerID
	// has already verified domain.
	DomainVerifiedByOther(ctx context.Context, domain, providerID string) (bool, error)
	Delete(ctx context.Context, organizationID, providerID string) error
	FindByDomain(ctx context.Context, domain string) (Provider, error)
	FindByID(ctx context.Context, providerID string) (Provider, error)
}

type Authorizer interface {
	Membership(ctx context.Context, userID, organizationID string) (organization.Role, error)
	RequireRole(ctx context.Context, userID, organizationID string, allowedRoles ...organization.Role) (organization.Role, error)
}

type OIDCGateway interface {
	ValidateConfiguration(configuration ProviderConfiguration, issuer string) error
	Discover(ctx context.Context, issuer string) (Discovery, error)
}

// TXTResolver looks up DNS TXT records. *net.Resolver satisfies it.
type TXTResolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

type Service struct {
	repository Repository
	authorizer Authorizer
	oidc       OIDCGateway
	resolver   TXTResolver
}

func NewService(repository Repository, authorizer Authorizer, oidc OIDCGateway, resolver TXTResolver) *Service {
	return &Service{
		repository: repository,
		authorizer: authorizer,
		oidc:       oidc,
		resolver:   resolver,
	}
}

func newVerificationToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate domain verification token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func (s *Service) List(ctx context.Context, userID, organizationID string) ([]Provider, error) {
	if _, err := s.authorizer.Membership(ctx, userID, organizationID); err != nil {
		return nil, err
	}

	providers, err := s.repository.List(ctx, organizationID)
	if err != nil {
		return nil, fmt.Errorf("list SSO providers: %w", err)
	}
	return providers, nil
}

type UpdateCommand struct {
	UserID         string
	OrganizationID string
	ProviderID     string
	Issuer         string
	Domain         string
	Configuration  ProviderConfiguration
}

type CreateCommand struct {
	UserID         string
	OrganizationID string
	Issuer         string
	Domain         string
	Configuration  ProviderConfiguration
}

func (s *Service) Create(ctx context.Context, command CreateCommand) error {
	if _, err := s.authorizer.RequireRole(ctx, command.UserID, command.OrganizationID, organization.RoleOwner, organization.RoleAdmin); err != nil {
		return err
	}
	domain, err := NormalizeDomain(command.Domain)
	if err != nil {
		return err
	}
	if err := s.oidc.ValidateConfiguration(command.Configuration, command.Issuer); err != nil {
		return fmt.Errorf("validate SSO provider: %w", err)
	}
	taken, err := s.repository.DomainVerifiedByOther(ctx, domain, "")
	if err != nil {
		return fmt.Errorf("check SSO domain: %w", err)
	}
	if taken {
		return ErrDomainTaken
	}
	token, err := newVerificationToken()
	if err != nil {
		return err
	}
	// A random provider ID: deriving it from the domain would let whoever
	// claims a domain first block its real owner from ever adding it.
	providerID := "sso-" + uuid.NewString()
	if err := s.repository.Create(ctx, uuid.NewString(), command.OrganizationID, providerID, command.Issuer, domain, token, command.Configuration); err != nil {
		return fmt.Errorf("create SSO provider: %w", err)
	}
	return nil
}

func (s *Service) Update(ctx context.Context, command UpdateCommand) error {
	if _, err := s.authorizer.RequireRole(ctx, command.UserID, command.OrganizationID, organization.RoleOwner, organization.RoleAdmin); err != nil {
		return err
	}
	domain, err := NormalizeDomain(command.Domain)
	if err != nil {
		return err
	}
	if err := s.oidc.ValidateConfiguration(command.Configuration, command.Issuer); err != nil {
		return fmt.Errorf("validate SSO provider: %w", err)
	}
	token, err := newVerificationToken()
	if err != nil {
		return err
	}
	if err := s.repository.Update(ctx, command.OrganizationID, command.ProviderID, command.Issuer, domain, token, command.Configuration); err != nil {
		return fmt.Errorf("update SSO provider: %w", err)
	}
	return nil
}

// VerifyDomain checks the provider's DNS TXT record and, when it carries the
// provider's token, marks the domain as verified so the provider can be used
// for sign-in.
func (s *Service) VerifyDomain(ctx context.Context, userID, organizationID, providerID string) (Provider, error) {
	if _, err := s.authorizer.RequireRole(ctx, userID, organizationID, organization.RoleOwner, organization.RoleAdmin); err != nil {
		return Provider{}, err
	}
	provider, err := s.repository.FindByID(ctx, providerID)
	if err != nil {
		return Provider{}, fmt.Errorf("find SSO provider for verification: %w", err)
	}
	if provider.OrganizationID == nil || *provider.OrganizationID != organizationID {
		return Provider{}, ErrProviderNotFound
	}
	if provider.DomainVerified() {
		return provider, nil
	}

	records, err := s.resolver.LookupTXT(ctx, provider.VerificationRecordName())
	if err != nil {
		return Provider{}, fmt.Errorf("%w: %v", ErrDomainLookupFailed, err)
	}
	expected := provider.VerificationRecordValue()
	found := false
	for _, record := range records {
		if strings.TrimSpace(record) == expected {
			found = true
			break
		}
	}
	if !found {
		return Provider{}, ErrDomainNotVerified
	}

	if err := s.repository.MarkDomainVerified(ctx, organizationID, providerID, provider.Domain); err != nil {
		return Provider{}, fmt.Errorf("mark SSO domain verified: %w", err)
	}
	now := time.Now()
	provider.DomainVerifiedAt = &now
	return provider, nil
}

func (s *Service) Delete(ctx context.Context, userID, organizationID, providerID string) error {
	if _, err := s.authorizer.RequireRole(ctx, userID, organizationID, organization.RoleOwner, organization.RoleAdmin); err != nil {
		return err
	}
	if err := s.repository.Delete(ctx, organizationID, providerID); err != nil {
		return fmt.Errorf("delete SSO provider: %w", err)
	}
	return nil
}

func (s *Service) Discover(ctx context.Context, issuer string) (Discovery, error) {
	if issuer == "" {
		return Discovery{}, ErrIssuerRequired
	}
	discovery, err := s.oidc.Discover(ctx, issuer)
	if err != nil {
		return Discovery{}, fmt.Errorf("discover SSO provider: %w", err)
	}
	if discovery.Scopes == nil {
		discovery.Scopes = []string{}
	}
	return discovery, nil
}

func (s *Service) FindByDomain(ctx context.Context, domain string) (Provider, error) {
	provider, err := s.repository.FindByDomain(ctx, domain)
	if err != nil {
		return Provider{}, fmt.Errorf("find SSO provider by domain: %w", err)
	}
	return provider, nil
}

func (s *Service) FindByID(ctx context.Context, providerID string) (Provider, error) {
	provider, err := s.repository.FindByID(ctx, providerID)
	if err != nil {
		return Provider{}, fmt.Errorf("find SSO provider by ID: %w", err)
	}
	return provider, nil
}
