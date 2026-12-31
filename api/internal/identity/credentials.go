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
	// ErrInvitationSignupDenied: while registration is disabled, only an
	// invitation from an instance admin can create an account. Otherwise any
	// member could mint accounts by inviting addresses to their own
	// organization, e.g. to bring a banned user back.
	ErrInvitationSignupDenied = errors.New("only invitations from an instance administrator can create an account")
)

const (
	defaultPasswordHashCost = 12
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
	// CreateInvitedCredentialUser creates the user only while the invitation is
	// pending, sent by an instance admin and addressed to the user's email, and
	// no account exists for that address in any letter case. It returns
	// ErrInvalidInvitation, ErrInvitationSignupDenied, ErrInvitationEmail or
	// ErrEmailInUse otherwise. The invitation itself is not accepted: that still
	// requires signing in with the verified address.
	CreateInvitedCredentialUser(ctx context.Context, user CredentialUser, accountID, passwordHash, invitationID string) error
	// SignupInvitation returns a pending, unexpired invitation, or
	// ErrInvalidInvitation.
	SignupInvitation(ctx context.Context, invitationID string) (SignupInvitation, error)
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

// SignupInvitation is what signup needs to know about an invitation.
type SignupInvitation struct {
	Email       string
	InviterRole string
}

// AllowsSignup reports whether the invitation may create an account while
// registration is disabled.
func (i SignupInvitation) AllowsSignup() bool {
	return i.InviterRole == "admin"
}

type CredentialConfig struct {
	RegistrationEnabled bool
	// PasswordHashCost overrides the bcrypt cost factor when > 0.
	// Production leaves this unset to use defaultPasswordHashCost (12).
	PasswordHashCost int
}

type CredentialService struct {
	repository CredentialRepository
	sessions   *SessionService
	mailer     CredentialMailer
	config     CredentialConfig
	lockout    *loginLockout
	now        func() time.Time

	dummyHashOnce sync.Once
	dummyHash     []byte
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

// spendPasswordCheck runs a bcrypt comparison against a throwaway hash, so a
// sign-in for an unknown email or an account without a password takes as
// long as one with a wrong password.
func (s *CredentialService) spendPasswordCheck(password string) {
	s.dummyHashOnce.Do(func() {
		hash, err := bcrypt.GenerateFromPassword([]byte("shopmon-timing-equalizer"), s.passwordHashCost())
		if err == nil {
			s.dummyHash = hash
		}
	})
	if s.dummyHash != nil {
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
	}
}

func (s *CredentialService) passwordHashCost() int {
	if s.config.PasswordHashCost > 0 {
		return s.config.PasswordHashCost
	}
	return defaultPasswordHashCost
}

// ResetLockout clears in-memory failed login counters. Intended for test harnesses
// reusing a CredentialService instance across isolated test cases.
func (s *CredentialService) ResetLockout() {
	s.lockout.mu.Lock()
	defer s.lockout.mu.Unlock()
	clear(s.lockout.entries)
}

type SignUpCommand struct {
	Email    string
	Password string
	Name     string
	// InvitationID is the organization invitation the person signs up from.
	// A valid invitation allows signup even when registration is disabled.
	InvitationID string
}

type Authentication struct {
	Token string
	User  CredentialUser
}

func (s *CredentialService) SignUp(ctx context.Context, command SignUpCommand) error {
	// Surrounding whitespace would otherwise yield distinct stored addresses
	// for the same mailbox.
	command.Email = strings.TrimSpace(command.Email)
	// With open registration an invitation changes nothing at signup; the
	// person accepts it after signing in.
	if command.InvitationID != "" && !s.config.RegistrationEnabled {
		return s.signUpInvited(ctx, command)
	}
	if !s.config.RegistrationEnabled {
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
	hash, err := bcrypt.GenerateFromPassword([]byte(command.Password), s.passwordHashCost())
	if err != nil {
		return fmt.Errorf("hash signup password: %w", err)
	}
	user := CredentialUser{ID: uuid.NewString(), Name: command.Name, Email: command.Email, Role: "user"}
	if err := s.repository.CreateCredentialUser(ctx, user, uuid.NewString(), string(hash)); err != nil {
		return fmt.Errorf("create credential user: %w", err)
	}

	if err := s.SendEmailVerification(ctx, user.Email); err != nil {
		slog.ErrorContext(ctx, "failed to send email verification", "userID", user.ID, "error", err)
	}

	return nil
}

// signUpInvited creates an account from an instance admin's invitation while
// registration is disabled: the admin asking this person to join replaces the
// open-registration gate. It only permits creating the account: joining still
// goes through the regular accept flow, which requires a verified mailbox.
func (s *CredentialService) signUpInvited(ctx context.Context, command SignUpCommand) error {
	// Reject unusable invitations before anything touches the address, so a
	// made-up invitation cannot probe which emails have accounts.
	invitation, err := s.repository.SignupInvitation(ctx, command.InvitationID)
	if err != nil {
		return err
	}
	if !invitation.AllowsSignup() {
		return ErrInvitationSignupDenied
	}
	if !strings.EqualFold(strings.TrimSpace(invitation.Email), command.Email) {
		return ErrInvitationEmail
	}
	if len(command.Password) < 8 {
		return ErrPasswordTooShort
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(command.Password), s.passwordHashCost())
	if err != nil {
		return fmt.Errorf("hash signup password: %w", err)
	}
	user := CredentialUser{ID: uuid.NewString(), Name: command.Name, Email: command.Email, Role: "user"}
	err = s.repository.CreateInvitedCredentialUser(ctx, user, uuid.NewString(), string(hash), command.InvitationID)
	if errors.Is(err, ErrEmailInUse) {
		// Anyone can invite any address to their own organization, so a distinct
		// answer here would reveal which addresses have accounts. Respond as if
		// the account was created; the owner can simply sign in and accept.
		slog.InfoContext(ctx, "invited signup for an existing account ignored", "invitationID", command.InvitationID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("create invited credential user: %w", err)
	}
	if err := s.SendEmailVerification(ctx, user.Email); err != nil {
		slog.ErrorContext(ctx, "failed to send email verification", "userID", user.ID, "error", err)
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
			s.spendPasswordCheck(command.Password)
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
			s.spendPasswordCheck(command.Password)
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
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.passwordHashCost())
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
