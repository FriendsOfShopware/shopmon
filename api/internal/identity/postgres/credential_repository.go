package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/friendsofshopware/shopmon/api/internal/database/queries"
	"github.com/friendsofshopware/shopmon/api/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type CredentialRepository struct {
	pool    *pgxpool.Pool
	queries *queries.Queries
}

var _ identity.CredentialRepository = (*CredentialRepository)(nil)

func NewCredentialRepository(pool *pgxpool.Pool, q *queries.Queries) *CredentialRepository {
	return &CredentialRepository{pool: pool, queries: q}
}

func (r *CredentialRepository) EmailExists(ctx context.Context, email string) (bool, error) {
	if _, err := r.queries.GetUserByEmail(ctx, email); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("query user by email: %w", err)
	}
	return true, nil
}

func (r *CredentialRepository) CreateCredentialUser(ctx context.Context, user identity.CredentialUser, accountID, passwordHash string) error {
	return r.withTx(ctx, func(txq *queries.Queries) error {
		if _, err := txq.CreateUser(ctx, queries.CreateUserParams{ID: user.ID, Name: user.Name, Email: user.Email}); err != nil {
			return fmt.Errorf("insert user: %w", err)
		}
		if err := txq.CreateAccount(ctx, queries.CreateAccountParams{
			ID: accountID, AccountID: user.ID, ProviderID: "credential", UserID: user.ID, Password: &passwordHash,
		}); err != nil {
			return fmt.Errorf("insert credential account: %w", err)
		}
		return nil
	})
}

func (r *CredentialRepository) CreateInvitedCredentialUser(ctx context.Context, user identity.CredentialUser, accountID, passwordHash, invitationID string) error {
	return r.withTx(ctx, func(txq *queries.Queries) error {
		// Locking the invitation serializes concurrent signups from it, so the
		// case-insensitive address check below cannot be raced into duplicates.
		invitation, err := txq.LockPendingInvitation(ctx, invitationID)
		if errors.Is(err, pgx.ErrNoRows) {
			return identity.ErrInvalidInvitation
		}
		if err != nil {
			return fmt.Errorf("lock invitation: %w", err)
		}
		if !(identity.SignupInvitation{Email: invitation.Email, InviterRole: invitation.InviterRole}).AllowsSignup() {
			return identity.ErrInvitationSignupDenied
		}
		if !strings.EqualFold(strings.TrimSpace(invitation.Email), strings.TrimSpace(user.Email)) {
			return identity.ErrInvitationEmail
		}
		exists, err := txq.UserEmailExistsIgnoringCase(ctx, user.Email)
		if err != nil {
			return fmt.Errorf("check invited email: %w", err)
		}
		if exists {
			return identity.ErrEmailInUse
		}
		if _, err := txq.CreateUser(ctx, queries.CreateUserParams{ID: user.ID, Name: user.Name, Email: user.Email}); err != nil {
			return fmt.Errorf("insert user: %w", err)
		}
		if err := txq.CreateAccount(ctx, queries.CreateAccountParams{
			ID: accountID, AccountID: user.ID, ProviderID: "credential", UserID: user.ID, Password: &passwordHash,
		}); err != nil {
			return fmt.Errorf("insert credential account: %w", err)
		}
		return nil
	})
}

func (r *CredentialRepository) SignupInvitation(ctx context.Context, invitationID string) (identity.SignupInvitation, error) {
	invitation, err := r.queries.GetSignupInvitation(ctx, invitationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.SignupInvitation{}, identity.ErrInvalidInvitation
	}
	if err != nil {
		return identity.SignupInvitation{}, fmt.Errorf("query signup invitation: %w", err)
	}
	return identity.SignupInvitation{Email: invitation.Email, InviterRole: invitation.InviterRole}, nil
}

func (r *CredentialRepository) FindUserByEmail(ctx context.Context, email string) (identity.CredentialUser, error) {
	row, err := r.queries.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return identity.CredentialUser{}, identity.ErrUserNotFound
		}
		return identity.CredentialUser{}, fmt.Errorf("query user by email: %w", err)
	}
	var banExpires *time.Time
	if row.BanExpires.Valid {
		value := row.BanExpires.Time
		banExpires = &value
	}
	return identity.CredentialUser{
		ID: row.ID, Name: row.Name, Email: row.Email, EmailVerified: row.EmailVerified,
		Image: row.Image, Role: row.Role,
		Ban: identity.Ban{Enabled: row.Banned != nil && *row.Banned, ExpiresAt: banExpires},
	}, nil
}

func (r *CredentialRepository) CredentialPassword(ctx context.Context, userID string) (string, error) {
	account, err := r.queries.GetAccountByProviderAndUser(ctx, queries.GetAccountByProviderAndUserParams{ProviderID: "credential", UserID: userID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", identity.ErrPasswordNotSet
		}
		return "", fmt.Errorf("query credential account: %w", err)
	}
	if account.Password == nil {
		return "", identity.ErrPasswordNotSet
	}
	return *account.Password, nil
}

func (r *CredentialRepository) CreateVerification(ctx context.Context, verification identity.Verification) error {
	if err := r.queries.CreateVerification(ctx, queries.CreateVerificationParams{
		ID: verification.ID, Identifier: verification.Identifier, Value: verification.Token,
		ExpiresAt: pgtype.Timestamp{Time: verification.ExpiresAt, Valid: true},
	}); err != nil {
		return fmt.Errorf("insert verification: %w", err)
	}
	return nil
}

func (r *CredentialRepository) FindVerification(ctx context.Context, token string) (identity.Verification, error) {
	row, err := r.queries.GetVerificationByValue(ctx, token)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return identity.Verification{}, identity.ErrInvalidVerification
		}
		return identity.Verification{}, fmt.Errorf("query verification: %w", err)
	}
	return identity.Verification{ID: row.ID, Identifier: row.Identifier, Token: row.Value, ExpiresAt: row.ExpiresAt.Time}, nil
}

func (r *CredentialRepository) VerifyEmail(ctx context.Context, userID, email, verificationID string) error {
	return r.withTx(ctx, func(txq *queries.Queries) error {
		updated, err := txq.ConfirmUserEmail(ctx, queries.ConfirmUserEmailParams{ID: userID, Email: email, VerificationID: verificationID})
		if err != nil {
			return fmt.Errorf("mark user email verified: %w", err)
		}
		if updated == 0 {
			return identity.ErrInvalidVerification
		}
		if err := txq.DeleteUserSessions(ctx, userID); err != nil {
			return fmt.Errorf("revoke sessions before email verification: %w", err)
		}
		return nil
	})
}

func (r *CredentialRepository) ResetPassword(ctx context.Context, userID, _ string, passwordHash string) error {
	return r.withTx(ctx, func(txq *queries.Queries) error {
		if err := txq.UpdateUserPassword(ctx, queries.UpdateUserPasswordParams{Password: &passwordHash, UserID: userID}); err != nil {
			return fmt.Errorf("update credential password: %w", err)
		}
		if err := txq.DeleteUserSessions(ctx, userID); err != nil {
			return fmt.Errorf("delete user sessions: %w", err)
		}
		// Every outstanding reset link stops working, not just the one used.
		if err := txq.DeletePasswordResetVerifications(ctx, userID); err != nil {
			return fmt.Errorf("delete password reset verifications: %w", err)
		}
		return nil
	})
}

func (r *CredentialRepository) withTx(ctx context.Context, operation func(*queries.Queries) error) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := operation(r.queries.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}
