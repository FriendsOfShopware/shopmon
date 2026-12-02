package identity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrRegistrationDisabled = errors.New("registration is disabled")
	ErrEmailUnverified      = errors.New("check your mailbox and verify your email before signing in")
	ErrInvalidCredentials   = errors.New("invalid email or password")
	ErrAccountBanned        = errors.New("account is banned")
	ErrInvalidVerification  = errors.New("invalid or expired verification")
	ErrInvalidInvitation    = errors.New("invitation is invalid or expired")
	ErrInvitationEmail      = errors.New("email does not match the invitation")
)

const (
	maxFailedAttempts       = 5
	loginLockoutDuration    = 15 * time.Minute
	emailVerificationExpiry = 24 * time.Hour
	passwordResetExpiry     = time.Hour
)

type LockoutError struct {
	RetryAfter time.Duration
}

func (e *LockoutError) Error() string {
	return "account temporarily locked"
}

type CredentialUser struct {
	ID            string
	Name          string
	Email         string
	EmailVerified bool
	Image         *string
	Role          string
	Ban           Ban
}

type Verification struct {
	ID         string
	Identifier string
	Token      string
	ExpiresAt  time.Time
}

type CredentialRepository interface {
	EmailExists(ctx context.Context, email string) (bool, error)
	CreateCredentialUser(ctx context.Context, user CredentialUser, accountID, passwordHash string) error
	FindUserByEmail(ctx context.Context, email string) (CredentialUser, error)
	CredentialPassword(ctx context.Context, userID string) (string, error)
	CreateVerification(ctx context.Context, verification Verification) error
	FindVerification(ctx context.Context, token string) (Verification, error)
	VerifyEmail(ctx context.Context, userID, email, verificationID string) error
	ResetPassword(ctx context.Context, userID, verificationID, passwordHash string) error
}

type CredentialMailer interface {
	SendConfirmation(ctx context.Context, recipient, name, token string) error
	SendPasswordReset(ctx context.Context, recipient, name, token string) error
}

// SignupInvitations lets an invited person register while public registration
// is disabled. The invitation link proves the person was invited by an
// organization admin, so it replaces the open-registration gate.
type SignupInvitations interface {
	PendingInvitationEmail(ctx context.Context, invitationID string) (email string, found bool, err error)
	AcceptInvitation(ctx context.Context, invitationID, userID, userEmail string) error
}

type CredentialConfig struct {
	RegistrationEnabled bool
	// Invitations is optional; without it only open registration is possible.
	Invitations SignupInvitations
}

type CredentialService struct {
	repository CredentialRepository
	sessions   *SessionService
	mailer     CredentialMailer
	config     CredentialConfig
	lockout    *loginLockout
	now        func() time.Time
}

func NewCredentialService(repository CredentialRepository, sessions *SessionService, mailer CredentialMailer, config CredentialConfig) *CredentialService {
	return &CredentialService{
		repository: repository,
		sessions:   sessions,
		mailer:     mailer,
		config:     config,
		lockout:    newLoginLockout(),
		now:        time.Now,
	}
}

type SignUpCommand struct {
	Email    string
	Password string
	Name     string
	// InvitationID is the organization invitation the person signs up from.
	// A valid invitation allows signup even when registration is disabled and
	// is accepted for the new account.
	InvitationID string
}

type Authentication struct {
	Token string
	User  CredentialUser
}

func (s *CredentialService) SignUp(ctx context.Context, command SignUpCommand) error {
	if command.InvitationID != "" {
		if err := s.checkInvitation(ctx, command.InvitationID, command.Email); err != nil {
			return err
		}
	} else if !s.config.RegistrationEnabled {
		return ErrRegistrationDisabled
	}
	if len(command.Password) < 8 {
		return ErrPasswordTooShort
	}
	exists, err := s.repository.EmailExists(ctx, command.Email)
	if err != nil {
		return fmt.Errorf("check signup email: %w", err)
	}
	if exists {
		return ErrEmailInUse
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(command.Password), 12)
	if err != nil {
		return fmt.Errorf("hash signup password: %w", err)
	}
	user := CredentialUser{ID: uuid.NewString(), Name: command.Name, Email: command.Email, Role: "user"}
	if err := s.repository.CreateCredentialUser(ctx, user, uuid.NewString(), string(hash)); err != nil {
		return fmt.Errorf("create credential user: %w", err)
	}

	if command.InvitationID != "" {
		// The account exists either way; on failure the person can still accept
		// through the invitation link after signing in.
		if err := s.config.Invitations.AcceptInvitation(ctx, command.InvitationID, user.ID, user.Email); err != nil {
			slog.ErrorContext(ctx, "failed to accept invitation on signup", "userID", user.ID, "invitationID", command.InvitationID, "error", err)
		}
	}

	if err := s.SendEmailVerification(ctx, user.Email); err != nil {
		slog.ErrorContext(ctx, "failed to send email verification", "userID", user.ID, "error", err)
	}

	return nil
}

// checkInvitation ensures the signup uses a pending invitation addressed to
// email. The account keeps the address as typed: sign-in matches it exactly,
// while invitation acceptance ignores case.
func (s *CredentialService) checkInvitation(ctx context.Context, invitationID, email string) error {
	if s.config.Invitations == nil {
		return ErrInvalidInvitation
	}
	invitedEmail, found, err := s.config.Invitations.PendingInvitationEmail(ctx, invitationID)
	if err != nil {
		return fmt.Errorf("check signup invitation: %w", err)
	}
	if !found {
		return ErrInvalidInvitation
	}
	if !strings.EqualFold(strings.TrimSpace(email), strings.TrimSpace(invitedEmail)) {
		return ErrInvitationEmail
	}
	return nil
}

func (s *CredentialService) RequestEmailVerification(ctx context.Context, email string) error {
	user, err := s.repository.FindUserByEmail(ctx, email)
	if errors.Is(err, ErrUserNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find confirmation recovery user: %w", err)
	}
	if user.EmailVerified || user.Ban.ActiveAt(s.now()) {
		return nil
	}
	return s.SendEmailVerification(ctx, user.Email)
}

func (s *CredentialService) SendEmailVerification(ctx context.Context, email string) error {
	user, err := s.repository.FindUserByEmail(ctx, email)
	if err != nil {
		return fmt.Errorf("find email verification user: %w", err)
	}
	token, err := randomToken()
	if err != nil {
		return fmt.Errorf("generate email verification token: %w", err)
	}
	if err := s.repository.CreateVerification(ctx, Verification{
		ID: uuid.NewString(), Identifier: "verify-email:" + user.ID + ":" + user.Email, Token: token,
		ExpiresAt: s.now().Add(emailVerificationExpiry),
	}); err != nil {
		return fmt.Errorf("create email verification: %w", err)
	}
	if s.mailer != nil {
		if err := s.mailer.SendConfirmation(ctx, user.Email, user.Name, token); err != nil {
			return fmt.Errorf("send email confirmation: %w", err)
		}
	}
	return nil
}

type SignInCommand struct {
	Email    string
	Password string
	Session  SessionMetadata
}

func (s *CredentialService) SignIn(ctx context.Context, command SignInCommand) (Authentication, error) {
	if retryAfter, locked := s.lockout.locked(command.Email, s.now()); locked {
		return Authentication{}, &LockoutError{RetryAfter: retryAfter}
	}
	user, err := s.repository.FindUserByEmail(ctx, command.Email)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			s.lockout.recordFailure(command.Email, s.now())
			return Authentication{}, ErrInvalidCredentials
		}
		return Authentication{}, fmt.Errorf("find sign-in user: %w", err)
	}
	if user.Ban.ActiveAt(s.now()) {
		return Authentication{}, ErrAccountBanned
	}
	passwordHash, err := s.repository.CredentialPassword(ctx, user.ID)
	if err != nil {
		if errors.Is(err, ErrPasswordNotSet) {
			s.lockout.recordFailure(command.Email, s.now())
			return Authentication{}, ErrInvalidCredentials
		}
		return Authentication{}, fmt.Errorf("load sign-in credential: %w", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(command.Password)); err != nil {
		s.lockout.recordFailure(command.Email, s.now())
		return Authentication{}, ErrInvalidCredentials
	}
	if !user.EmailVerified {
		// Allow accounts with expired or legacy confirmation links to verify
		// ownership without granting access before confirmation.
		if err := s.SendEmailVerification(ctx, user.Email); err != nil {
			slog.ErrorContext(ctx, "failed to resend email verification", "userID", user.ID, "error", err)
		}
		return Authentication{}, ErrEmailUnverified
	}
	s.lockout.reset(command.Email)
	token, err := s.sessions.Issue(ctx, user.ID, command.Session)
	if err != nil {
		return Authentication{}, fmt.Errorf("issue sign-in session: %w", err)
	}
	return Authentication{Token: token, User: user}, nil
}

func (s *CredentialService) VerifyEmail(ctx context.Context, token string) error {
	verification, err := s.repository.FindVerification(ctx, token)
	if err != nil {
		return err
	}
	parts := strings.SplitN(verification.Identifier, ":", 3)
	if len(parts) != 3 || parts[0] != "verify-email" {
		return ErrInvalidVerification
	}
	user, err := s.repository.FindUserByEmail(ctx, parts[2])
	if err != nil {
		return fmt.Errorf("find verification user: %w", err)
	}
	if user.ID != parts[1] {
		return ErrInvalidVerification
	}
	if err := s.repository.VerifyEmail(ctx, user.ID, user.Email, verification.ID); err != nil {
		return fmt.Errorf("verify user email: %w", err)
	}
	return nil
}

func (s *CredentialService) RequestPasswordReset(ctx context.Context, email string) error {
	user, err := s.repository.FindUserByEmail(ctx, email)
	if errors.Is(err, ErrUserNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find password reset user: %w", err)
	}
	token, err := randomToken()
	if err != nil {
		return fmt.Errorf("generate password reset token: %w", err)
	}
	if err := s.repository.CreateVerification(ctx, Verification{
		ID: uuid.NewString(), Identifier: user.ID, Token: token,
		ExpiresAt: s.now().Add(passwordResetExpiry),
	}); err != nil {
		return fmt.Errorf("create password reset verification: %w", err)
	}
	if s.mailer != nil {
		if err := s.mailer.SendPasswordReset(ctx, email, user.Name, token); err != nil {
			slog.ErrorContext(ctx, "failed to send password reset email", "userID", user.ID, "error", err)
		}
	}
	return nil
}

func (s *CredentialService) ResetPassword(ctx context.Context, token, password string) (string, error) {
	if len(password) < 8 {
		return "", ErrPasswordTooShort
	}
	verification, err := s.repository.FindVerification(ctx, token)
	if err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return "", fmt.Errorf("hash reset password: %w", err)
	}
	if err := s.repository.ResetPassword(ctx, verification.Identifier, verification.ID, string(hash)); err != nil {
		return "", fmt.Errorf("reset credential password: %w", err)
	}
	return verification.Identifier, nil
}

type lockoutEntry struct {
	failures int
	lockedAt time.Time
	lastSeen time.Time
}

type loginLockout struct {
	mu      sync.Mutex
	entries map[string]*lockoutEntry
}

func newLoginLockout() *loginLockout {
	return &loginLockout{entries: make(map[string]*lockoutEntry)}
}

func (l *loginLockout) locked(email string, now time.Time) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := credentialEmailKey(email)
	entry, ok := l.entries[key]
	if !ok || entry.failures < maxFailedAttempts {
		return 0, false
	}
	remaining := loginLockoutDuration - now.Sub(entry.lockedAt)
	if remaining <= 0 {
		delete(l.entries, key)
		return 0, false
	}
	return remaining, true
}

func (l *loginLockout) recordFailure(email string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := credentialEmailKey(email)
	entry, ok := l.entries[key]
	if !ok {
		entry = &lockoutEntry{}
		l.entries[key] = entry
	}
	entry.failures++
	entry.lastSeen = now
	if entry.failures == maxFailedAttempts {
		entry.lockedAt = now
	}
	for candidate, value := range l.entries {
		if now.Sub(value.lastSeen) > loginLockoutDuration {
			delete(l.entries, candidate)
		}
	}
}

func (l *loginLockout) reset(email string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, credentialEmailKey(email))
}

func credentialEmailKey(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
