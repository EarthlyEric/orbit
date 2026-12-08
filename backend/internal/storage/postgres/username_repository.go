package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// usernameAdvisoryLockClass namespaces the per-username advisory locks.
const usernameAdvisoryLockClass = 713024010

// UsernameChangeInterval is the minimum time between two username changes of
// a confirmed account (ADR 0030 §1).
const UsernameChangeInterval = 30 * 24 * time.Hour

// reserveUsername serializes every claim of one username inside tx and fails
// with auth.ErrUsernameUnavailable when the name was retired by another
// account. userID is empty for new accounts. The users_username_key unique
// index still guards live names; callers map its violation with
// usernameConflict.
func reserveUsername(ctx context.Context, tx pgx.Tx, username, userID string) error {
	if _, err := tx.Exec(ctx,
		"SELECT pg_advisory_xact_lock($1, hashtext(lower($2)))",
		usernameAdvisoryLockClass, username,
	); err != nil {
		return err
	}
	var retiredBy string
	err := tx.QueryRow(ctx,
		"SELECT user_id::text FROM retired_usernames WHERE username=$1::citext", username,
	).Scan(&retiredBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if retiredBy != userID {
		return auth.ErrUsernameUnavailable
	}
	return nil
}

func usernameConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_username_key"
}

// ChangeUsername sets or confirms the caller's username. A migrated account
// (username_confirmed=false) may confirm or change it once without the 30-day
// limit; later changes need UsernameChangeInterval since the last change. The
// previous name is retired for this account only.
func (s Store) ChangeUsername(ctx context.Context, userID, username string, now time.Time) (auth.User, error) {
	if userID == "" || now.IsZero() {
		return auth.User{}, auth.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.User{}, err
	}
	defer tx.Rollback(ctx)

	var current string
	var confirmed bool
	var changedAt *time.Time
	err = tx.QueryRow(ctx, `
		SELECT username::text, username_confirmed, username_changed_at
		FROM users WHERE id=$1::uuid AND status='active'
		FOR UPDATE`, userID,
	).Scan(&current, &confirmed, &changedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return auth.User{}, err
	}
	if current != username {
		if confirmed && changedAt != nil && now.Sub(*changedAt) < UsernameChangeInterval {
			return auth.User{}, auth.ErrUsernameChangeTooSoon
		}
		if err = reserveUsername(ctx, tx, username, userID); err != nil {
			return auth.User{}, err
		}
	}

	var user auth.User
	err = tx.QueryRow(ctx, `
		UPDATE users
		SET username=$2::citext,
		    username_confirmed=true,
		    username_changed_at=CASE WHEN username=$2::citext THEN username_changed_at ELSE $3 END,
		    updated_at=$3
		WHERE id=$1::uuid
		RETURNING id::text, username::text, display_name, status, role, created_at, can_invite_users, username_confirmed`,
		userID, username, now.UTC(),
	).Scan(&user.ID, &user.Username, &user.DisplayName, &user.Status, &user.Role,
		&user.CreatedAt, &user.InvitePermission, &user.UsernameConfirmed)
	if usernameConflict(err) {
		return auth.User{}, auth.ErrUsernameUnavailable
	}
	if err != nil {
		return auth.User{}, err
	}
	if current != username {
		if _, err = tx.Exec(ctx, `
			INSERT INTO retired_usernames (username, user_id, retired_at)
			VALUES ($1::citext, $2::uuid, $3)
			ON CONFLICT (username) DO NOTHING`,
			current, userID, now.UTC(),
		); err != nil {
			return auth.User{}, err
		}
		// Returning to one of the account's own retired names un-retires it.
		if _, err = tx.Exec(ctx,
			"DELETE FROM retired_usernames WHERE username=$1::citext AND user_id=$2::uuid",
			username, userID,
		); err != nil {
			return auth.User{}, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.User{}, err
	}
	return user, nil
}
