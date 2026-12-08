package postgres

import (
	"context"
	"errors"
	"time"

	"example.com/orbit/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// deviceLinkLockKey serializes request creation so the outstanding cap is
// exact under concurrency.
const deviceLinkLockKey = 713024023

// CreateDeviceLink stores a QR device link request (ADR 0030 §6). Only the
// digests of the pairing code and the claim token are stored.
func (s Store) CreateDeviceLink(
	ctx context.Context,
	codeHash, claimHash []byte,
	deviceName *string,
	now, expiresAt time.Time,
) error {
	if len(codeHash) != 32 || len(claimHash) != 32 || now.IsZero() || !expiresAt.After(now) {
		return auth.ErrInvalidInput
	}
	now = now.UTC()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", deviceLinkLockKey); err != nil {
		return err
	}
	var outstanding int
	if err = tx.QueryRow(ctx, `
		SELECT count(*) FROM device_link_requests
		WHERE expires_at>$1 AND claimed_at IS NULL`, now,
	).Scan(&outstanding); err != nil {
		return err
	}
	if outstanding >= auth.MaxOutstandingDeviceLinks {
		return auth.ErrRateLimited
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO device_link_requests (code_hash, claim_hash, device_name, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5)`,
		codeHash, claimHash, deviceName, now, expiresAt.UTC(),
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ApproveDeviceLink binds an open request to the approving session. The
// session, the account and its auth revision are re-read under lock, so a
// revoked session or a concurrent password reset cannot approve.
func (s Store) ApproveDeviceLink(
	ctx context.Context,
	principal auth.Principal,
	codeHash []byte,
	requestID string,
	now time.Time,
) (auth.DeviceLinkApproval, error) {
	if !auth.IsCanonicalUUID(principal.SessionID) || !auth.IsCanonicalUUID(principal.UserID) ||
		len(codeHash) != 32 || requestID == "" || now.IsZero() {
		return auth.DeviceLinkApproval{}, auth.ErrInvalidInput
	}
	now = now.UTC()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return auth.DeviceLinkApproval{}, err
	}
	defer tx.Rollback(ctx)

	var authRevision int64
	err = tx.QueryRow(ctx, `
		SELECT u.auth_revision
		FROM sessions s
		JOIN users u ON u.id=s.user_id
		WHERE s.id=$1::uuid AND s.user_id=$2::uuid
		  AND s.revoked_at IS NULL AND s.expires_at>$3
		  AND s.auth_revision=u.auth_revision AND u.status='active'
		FOR SHARE OF s, u`,
		principal.SessionID, principal.UserID, now,
	).Scan(&authRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.DeviceLinkApproval{}, auth.ErrUnauthenticated
	}
	if err != nil {
		return auth.DeviceLinkApproval{}, err
	}

	var deviceName pgtype.Text
	err = tx.QueryRow(ctx, `
		UPDATE device_link_requests
		SET approved_by=$2::uuid, approver_session_id=$3::uuid,
		    approved_auth_revision=$4, approved_at=$5
		WHERE code_hash=$1 AND approved_at IS NULL AND expires_at>$5
		RETURNING device_name`,
		codeHash, principal.UserID, principal.SessionID, authRevision, now,
	).Scan(&deviceName)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.DeviceLinkApproval{}, auth.ErrDeviceLinkFailed
	}
	if err != nil {
		return auth.DeviceLinkApproval{}, err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO admin_audit_events (
			actor_user_id, action, target_type, target_id, result,
			reason, request_id, occurred_at
		) VALUES ($1::uuid, 'auth.device_link.approved', 'user', $1::uuid, 'success', $2, $3, $4)`,
		principal.UserID, auth.DeviceLinkApprovedReason, requestID, now,
	); err != nil {
		return auth.DeviceLinkApproval{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return auth.DeviceLinkApproval{}, err
	}
	approval := auth.DeviceLinkApproval{ApprovedAt: now}
	if deviceName.Valid {
		name := deviceName.String
		approval.DeviceName = &name
	}
	return approval, nil
}

// ClaimDeviceLink creates the new device's session in the same transaction
// that marks the request claimed. The approving session must still be live
// and the account active at the approved auth revision: logging out the
// approving device, a password reset or a suspension between approval and
// claim all make the claim fail.
func (s Store) ClaimDeviceLink(
	ctx context.Context,
	claimHash []byte,
	accessHash, refreshHash string,
	accessExpiresAt, expiresAt, now time.Time,
) error {
	if len(claimHash) != 32 || accessHash == "" || refreshHash == "" || now.IsZero() {
		return auth.ErrDeviceLinkFailed
	}
	now = now.UTC()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var requestID string
	var approvedBy, approverSessionID pgtype.Text
	var approvedRevision pgtype.Int8
	err = tx.QueryRow(ctx, `
		SELECT id::text, approved_by::text, approver_session_id::text, approved_auth_revision
		FROM device_link_requests
		WHERE claim_hash=$1 AND claimed_at IS NULL AND expires_at>$2
		FOR UPDATE`,
		claimHash, now,
	).Scan(&requestID, &approvedBy, &approverSessionID, &approvedRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrDeviceLinkFailed
	}
	if err != nil {
		return err
	}
	if !approvedBy.Valid {
		return auth.ErrDeviceLinkPending
	}

	var live bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM sessions s
			JOIN users u ON u.id=s.user_id
			WHERE s.id=$1::uuid AND s.user_id=$2::uuid
			  AND s.revoked_at IS NULL AND s.expires_at>$4
			  AND s.auth_revision=$3 AND u.auth_revision=$3 AND u.status='active'
		)`,
		approverSessionID.String, approvedBy.String, approvedRevision.Int64, now,
	).Scan(&live)
	if err != nil {
		return err
	}
	if !live {
		return auth.ErrDeviceLinkFailed
	}

	var sessionID string
	err = tx.QueryRow(ctx, `
		INSERT INTO sessions (
			user_id, access_hash, refresh_hash, access_expires_at, expires_at,
			last_used_at, auth_revision
		)
		SELECT id, $3, $4, $5, $6, $7, $2 FROM users
		WHERE id=$1::uuid AND status='active' AND auth_revision=$2
		RETURNING id::text`,
		approvedBy.String, approvedRevision.Int64, accessHash, refreshHash,
		accessExpiresAt.UTC(), expiresAt.UTC(), now,
	).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrDeviceLinkFailed
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE device_link_requests SET claimed_at=$2, session_id=$3::uuid
		WHERE id=$1::uuid`,
		requestID, now, sessionID,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
