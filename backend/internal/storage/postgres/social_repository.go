package postgres

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"example.com/orbit/backend/internal/social"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func friendshipPairKey(first, second string) string {
	first = strings.ToLower(first)
	second = strings.ToLower(second)
	if first < second {
		return first + ":" + second
	}
	return second + ":" + first
}

func lockActiveUsers(ctx context.Context, tx pgx.Tx, userIDs ...string) error {
	ids := append([]string(nil), userIDs...)
	sort.Strings(ids)
	for _, id := range ids {
		var status string
		err := tx.QueryRow(ctx, "SELECT status FROM users WHERE id=$1::uuid FOR UPDATE", id).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return social.ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "active" {
			return social.ErrNotFound
		}
	}
	return nil
}

type friendshipRecord struct {
	ID          string
	RequesterID string
	AddresseeID string
	Status      string
	BlockedBy   pgtype.Text
	DisplayName string
}

func loadFriendship(ctx context.Context, tx pgx.Tx, viewerID, friendshipID string, forUpdate bool) (friendshipRecord, error) {
	query := `
		SELECT f.id::text, f.requester_id::text, f.addressee_id::text, f.status,
		       f.blocked_by::text,
		       CASE WHEN f.requester_id=$2::uuid THEN a.display_name ELSE r.display_name END
		FROM friendships f
		JOIN users r ON r.id=f.requester_id
		JOIN users a ON a.id=f.addressee_id
		WHERE f.id=$1::uuid`
	if forUpdate {
		query += " FOR UPDATE OF f"
	}
	var record friendshipRecord
	err := tx.QueryRow(ctx, query, friendshipID, viewerID).Scan(
		&record.ID, &record.RequesterID, &record.AddresseeID, &record.Status,
		&record.BlockedBy, &record.DisplayName,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return friendshipRecord{}, social.ErrNotFound
	}
	if err != nil {
		return friendshipRecord{}, err
	}
	return record, nil
}

func (record friendshipRecord) public() social.Friendship {
	return social.Friendship{
		ID: record.ID, RequesterID: record.RequesterID, AddresseeID: record.AddresseeID,
		Status: record.Status, DisplayName: record.DisplayName,
	}
}

func (record friendshipRecord) participant(userID string) bool {
	return record.RequesterID == userID || record.AddresseeID == userID
}

func insertFriendshipEvent(ctx context.Context, tx pgx.Tx, friendshipID, actorID, action string, now time.Time) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO friendship_events (friendship_id, actor_id, action, occurred_at)
		VALUES ($1::uuid, $2::uuid, $3, $4)`,
		friendshipID, actorID, action, now.UTC())
	return err
}

type revokedGrantRecord struct {
	ID       string
	OwnerID  string
	ViewerID string
	Revision int64
}

// revokeGrantsBetween immediately invalidates both directions of sharing for a
// friendship and appends a minimal audit event. It never touches coordinates.
func revokeGrantsBetween(ctx context.Context, tx pgx.Tx, actorID, firstUserID, secondUserID, action string, now time.Time) error {
	rows, err := tx.Query(ctx, `
		UPDATE sharing_grants
		SET status='revoked', revision=revision+1, updated_at=$3,
		    revoked_at=COALESCE(revoked_at, $3), pause_reason=NULL
		WHERE status IN ('active', 'paused')
		  AND ((owner_id=$1::uuid AND viewer_id=$2::uuid) OR
		       (owner_id=$2::uuid AND viewer_id=$1::uuid))
		RETURNING id::text, owner_id::text, viewer_id::text, revision`,
		firstUserID, secondUserID, now.UTC())
	if err != nil {
		return err
	}
	var revoked []revokedGrantRecord
	for rows.Next() {
		var record revokedGrantRecord
		if err = rows.Scan(&record.ID, &record.OwnerID, &record.ViewerID, &record.Revision); err != nil {
			rows.Close()
			return err
		}
		revoked = append(revoked, record)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, record := range revoked {
		if _, err = tx.Exec(ctx, `
			INSERT INTO sharing_grant_events
				(grant_id, owner_id, viewer_id, actor_id, action, revision, occurred_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, $6, $7)`,
			record.ID, record.OwnerID, record.ViewerID, actorID, action, record.Revision, now.UTC(),
		); err != nil {
			return err
		}
		if err = insertRealtimeOutbox(
			ctx, tx, "sharing.revoked", record.OwnerID, &record.ViewerID, &record.Revision, now,
		); err != nil {
			return err
		}
	}
	return nil
}

func (s Store) ListFriendships(ctx context.Context, userID string) ([]social.Friendship, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT f.id::text, f.requester_id::text, f.addressee_id::text, f.status,
		       CASE WHEN f.requester_id=$1::uuid THEN a.display_name ELSE r.display_name END
		FROM friendships f
		JOIN users r ON r.id=f.requester_id
		JOIN users a ON a.id=f.addressee_id
		WHERE f.requester_id=$1::uuid OR f.addressee_id=$1::uuid
		ORDER BY f.updated_at DESC, f.id
		LIMIT 200`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]social.Friendship, 0)
	for rows.Next() {
		var record friendshipRecord
		if err = rows.Scan(&record.ID, &record.RequesterID, &record.AddresseeID, &record.Status, &record.DisplayName); err != nil {
			return nil, err
		}
		items = append(items, record.public())
	}
	return items, rows.Err()
}

func (s Store) Invite(ctx context.Context, requesterID, addresseeID string, now time.Time) (social.Friendship, error) {
	if requesterID == addresseeID {
		return social.Friendship{}, social.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return social.Friendship{}, err
	}
	defer tx.Rollback(ctx)
	if err = lockActiveUsers(ctx, tx, requesterID, addresseeID); err != nil {
		return social.Friendship{}, err
	}
	pairKey := friendshipPairKey(requesterID, addresseeID)
	var existingID string
	err = tx.QueryRow(ctx, "SELECT id::text FROM friendships WHERE pair_key=$1 FOR UPDATE", pairKey).Scan(&existingID)
	if errors.Is(err, pgx.ErrNoRows) {
		var friendshipID string
		err = tx.QueryRow(ctx, `
			INSERT INTO friendships (requester_id, addressee_id, pair_key, status, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3, 'pending', $4, $4)
			RETURNING id::text`,
			requesterID, addresseeID, pairKey, now.UTC(),
		).Scan(&friendshipID)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return social.Friendship{}, social.ErrConflict
			}
			return social.Friendship{}, err
		}
		if err = insertFriendshipEvent(ctx, tx, friendshipID, requesterID, "invited", now); err != nil {
			return social.Friendship{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			return social.Friendship{}, err
		}
		return social.Friendship{
			ID: friendshipID, RequesterID: requesterID, AddresseeID: addresseeID, Status: social.FriendshipPending,
		}, nil
	}
	if err != nil {
		return social.Friendship{}, err
	}
	record, err := loadFriendship(ctx, tx, requesterID, existingID, true)
	if err != nil {
		return social.Friendship{}, err
	}
	switch record.Status {
	case social.FriendshipPending, social.FriendshipAccepted, social.FriendshipBlocked:
		// A blocked user cannot bypass an active block by inviting again.
		return social.Friendship{}, social.ErrConflict
	case social.FriendshipDeclined, social.FriendshipRemoved:
		if err = insertFriendshipEvent(ctx, tx, record.ID, requesterID, "invited", now); err != nil {
			return social.Friendship{}, err
		}
		_, err = tx.Exec(ctx, `
			UPDATE friendships
			SET requester_id=$2::uuid, addressee_id=$3::uuid, status='pending',
			    blocked_by=NULL, updated_at=$4
			WHERE id=$1::uuid`,
			record.ID, requesterID, addresseeID, now.UTC())
		if err != nil {
			return social.Friendship{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			return social.Friendship{}, err
		}
		return social.Friendship{
			ID: record.ID, RequesterID: requesterID, AddresseeID: addresseeID, Status: social.FriendshipPending,
		}, nil
	default:
		return social.Friendship{}, social.ErrConflict
	}
}

func (s Store) AcceptInvitation(ctx context.Context, userID, friendshipID string, now time.Time) (social.Friendship, error) {
	return s.changeInvitation(ctx, userID, friendshipID, social.FriendshipAccepted, "accepted", now)
}

func (s Store) DeclineInvitation(ctx context.Context, userID, friendshipID string, now time.Time) (social.Friendship, error) {
	return s.changeInvitation(ctx, userID, friendshipID, social.FriendshipDeclined, "declined", now)
}

func (s Store) changeInvitation(ctx context.Context, userID, friendshipID, nextStatus, event string, now time.Time) (social.Friendship, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return social.Friendship{}, err
	}
	defer tx.Rollback(ctx)
	record, err := loadFriendship(ctx, tx, userID, friendshipID, true)
	if err != nil {
		return social.Friendship{}, err
	}
	if record.AddresseeID != userID {
		return social.Friendship{}, social.ErrForbidden
	}
	if record.Status != social.FriendshipPending {
		return social.Friendship{}, social.ErrConflict
	}
	if _, err = tx.Exec(ctx, `
		UPDATE friendships SET status=$2, updated_at=$3 WHERE id=$1::uuid`,
		record.ID, nextStatus, now.UTC(),
	); err != nil {
		return social.Friendship{}, err
	}
	if err = insertFriendshipEvent(ctx, tx, record.ID, userID, event, now); err != nil {
		return social.Friendship{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return social.Friendship{}, err
	}
	record.Status = nextStatus
	return record.public(), nil
}

func (s Store) BlockFriendship(ctx context.Context, userID, friendshipID string, now time.Time) (social.Friendship, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return social.Friendship{}, err
	}
	defer tx.Rollback(ctx)
	record, err := loadFriendship(ctx, tx, userID, friendshipID, true)
	if err != nil {
		return social.Friendship{}, err
	}
	if !record.participant(userID) {
		return social.Friendship{}, social.ErrForbidden
	}
	if record.Status == social.FriendshipBlocked {
		if record.BlockedBy.Valid && record.BlockedBy.String == userID {
			if err = tx.Commit(ctx); err != nil {
				return social.Friendship{}, err
			}
			return record.public(), nil
		}
		return social.Friendship{}, social.ErrForbidden
	}
	otherID := record.AddresseeID
	if otherID == userID {
		otherID = record.RequesterID
	}
	if err = revokeGrantsBetween(ctx, tx, userID, userID, otherID, "friendship_removed", now); err != nil {
		return social.Friendship{}, err
	}
	if err = disableGeofenceSubscriptionsForPair(ctx, tx, userID, otherID, now); err != nil {
		return social.Friendship{}, err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE friendships SET status='blocked', blocked_by=$2::uuid, updated_at=$3
		WHERE id=$1::uuid`,
		record.ID, userID, now.UTC(),
	); err != nil {
		return social.Friendship{}, err
	}
	if err = insertFriendshipEvent(ctx, tx, record.ID, userID, "blocked", now); err != nil {
		return social.Friendship{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return social.Friendship{}, err
	}
	record.Status = social.FriendshipBlocked
	record.BlockedBy = pgtype.Text{String: userID, Valid: true}
	return record.public(), nil
}

func (s Store) RemoveFriendship(ctx context.Context, userID, friendshipID string, now time.Time) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	record, err := loadFriendship(ctx, tx, userID, friendshipID, true)
	if err != nil {
		return err
	}
	if !record.participant(userID) {
		return social.ErrForbidden
	}
	if record.Status == social.FriendshipRemoved {
		return tx.Commit(ctx)
	}
	if record.Status == social.FriendshipBlocked && record.BlockedBy.Valid && record.BlockedBy.String != userID {
		return social.ErrForbidden
	}
	otherID := record.AddresseeID
	if otherID == userID {
		otherID = record.RequesterID
	}
	if err = revokeGrantsBetween(ctx, tx, userID, userID, otherID, "friendship_removed", now); err != nil {
		return err
	}
	if err = disableGeofenceSubscriptionsForPair(ctx, tx, userID, otherID, now); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE friendships SET status='removed', blocked_by=NULL, updated_at=$2
		WHERE id=$1::uuid`, record.ID, now.UTC()); err != nil {
		return err
	}
	if err = insertFriendshipEvent(ctx, tx, record.ID, userID, "removed", now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) ListGrants(ctx context.Context, ownerID string) ([]social.Grant, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT g.owner_id::text, g.viewer_id::text, g.status, g.revision,
		       g.can_view_latest, g.can_view_battery, g.can_view_history,
		       g.can_receive_geofence, g.can_view_place, g.pause_reason, viewer.display_name
		FROM sharing_grants g
		JOIN users viewer ON viewer.id=g.viewer_id
		WHERE g.owner_id=$1::uuid
		ORDER BY g.updated_at DESC, g.viewer_id
		LIMIT 200`, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]social.Grant, 0)
	for rows.Next() {
		var grant social.Grant
		if err = rows.Scan(
			&grant.OwnerID, &grant.ViewerID, &grant.Status, &grant.Revision,
			&grant.CanViewLatest, &grant.CanViewBattery, &grant.CanViewHistory,
			&grant.CanReceiveGeofence, &grant.CanViewPlace, &grant.PauseReason, &grant.ViewerDisplayName,
		); err != nil {
			return nil, err
		}
		items = append(items, grant)
	}
	return items, rows.Err()
}

func (s Store) PutGrant(ctx context.Context, ownerID, viewerID string, input social.GrantInput, now time.Time) (social.Grant, error) {
	if ownerID == viewerID || !input.CanViewLatest {
		return social.Grant{}, social.ErrInvalidInput
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return social.Grant{}, err
	}
	defer tx.Rollback(ctx)
	var friendshipStatus string
	err = tx.QueryRow(ctx, `
		SELECT status FROM friendships WHERE pair_key=$1 FOR UPDATE`,
		friendshipPairKey(ownerID, viewerID),
	).Scan(&friendshipStatus)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && friendshipStatus != social.FriendshipAccepted) {
		return social.Grant{}, social.ErrConflict
	}
	if err != nil {
		return social.Grant{}, err
	}
	if err = lockActiveUsers(ctx, tx, ownerID, viewerID); err != nil {
		return social.Grant{}, err
	}

	var grantID, currentStatus, viewerName string
	var revision int64
	var current social.GrantInput
	err = tx.QueryRow(ctx, `
		SELECT g.id::text, g.status, g.revision,
		       g.can_view_latest, g.can_view_battery, g.can_view_history,
		       g.can_receive_geofence, g.can_view_place, viewer.display_name
		FROM sharing_grants g
		JOIN users viewer ON viewer.id=g.viewer_id
		WHERE g.owner_id=$1::uuid AND g.viewer_id=$2::uuid
		FOR UPDATE OF g`, ownerID, viewerID,
	).Scan(
		&grantID, &currentStatus, &revision,
		&current.CanViewLatest, &current.CanViewBattery, &current.CanViewHistory,
		&current.CanReceiveGeofence, &current.CanViewPlace, &viewerName,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `
			INSERT INTO sharing_grants (
				owner_id, viewer_id, status, revision, can_view_latest, can_view_battery,
				can_view_history, can_receive_geofence, can_view_place, created_at, updated_at
			) VALUES ($1::uuid, $2::uuid, 'active', 1, $3, $4, $5, $6, $7, $8, $8)
			RETURNING id::text, (SELECT display_name FROM users WHERE id=$2::uuid)`,
			ownerID, viewerID, input.CanViewLatest, input.CanViewBattery,
			input.CanViewHistory, input.CanReceiveGeofence, input.CanViewPlace, now.UTC(),
		).Scan(&grantID, &viewerName)
		if err != nil {
			return social.Grant{}, err
		}
		revision = 1
		currentStatus = social.GrantActive
		if _, err = tx.Exec(ctx, `
			INSERT INTO sharing_grant_events
				(grant_id, owner_id, viewer_id, actor_id, action, revision, occurred_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $2::uuid, 'granted', $4, $5)`,
			grantID, ownerID, viewerID, revision, now.UTC(),
		); err != nil {
			return social.Grant{}, err
		}
	} else if err != nil {
		return social.Grant{}, err
	} else {
		if currentStatus == social.GrantActive && current == input {
			if err = tx.Commit(ctx); err != nil {
				return social.Grant{}, err
			}
			return social.Grant{
				OwnerID: ownerID, ViewerID: viewerID, Status: social.GrantActive, Revision: revision,
				CanViewLatest: input.CanViewLatest, CanViewBattery: input.CanViewBattery,
				CanViewHistory: input.CanViewHistory, CanReceiveGeofence: input.CanReceiveGeofence,
				CanViewPlace: input.CanViewPlace, ViewerDisplayName: viewerName,
			}, nil
		}
		revision++
		action := "updated"
		if currentStatus != social.GrantActive {
			action = "granted"
		}
		if _, err = tx.Exec(ctx, `
			UPDATE sharing_grants
			SET status='active', revision=$3, can_view_latest=$4, can_view_battery=$5,
			    can_view_history=$6, can_receive_geofence=$7, can_view_place=$8,
			    updated_at=$9, revoked_at=NULL, pause_reason=NULL
			WHERE id=$1::uuid AND owner_id=$2::uuid`,
			grantID, ownerID, revision, input.CanViewLatest, input.CanViewBattery,
			input.CanViewHistory, input.CanReceiveGeofence, input.CanViewPlace, now.UTC(),
		); err != nil {
			return social.Grant{}, err
		}
		if _, err = tx.Exec(ctx, `
			INSERT INTO sharing_grant_events
				(grant_id, owner_id, viewer_id, actor_id, action, revision, occurred_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $2::uuid, $4, $5, $6)`,
			grantID, ownerID, viewerID, action, revision, now.UTC(),
		); err != nil {
			return social.Grant{}, err
		}
	}
	if !input.CanReceiveGeofence {
		if err = disableGeofenceSubscriptions(ctx, tx, ownerID, viewerID, now); err != nil {
			return social.Grant{}, err
		}
	}
	if err = insertRealtimeOutbox(ctx, tx, "location.changed", ownerID, nil, nil, now); err != nil {
		return social.Grant{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return social.Grant{}, err
	}
	return social.Grant{
		OwnerID: ownerID, ViewerID: viewerID, Status: social.GrantActive, Revision: revision,
		CanViewLatest: input.CanViewLatest, CanViewBattery: input.CanViewBattery,
		CanViewHistory: input.CanViewHistory, CanReceiveGeofence: input.CanReceiveGeofence,
		CanViewPlace: input.CanViewPlace, ViewerDisplayName: viewerName,
	}, nil
}

// ResumeGrant re-activates a grant paused by an administrator-assisted reset
// of the viewer (ADR 0030 §5) with its stored scopes. Only the owner calls
// it; the friendship must still be accepted and both accounts active.
// ErrNotFound when no grant exists, ErrConflict when it is not paused.
func (s Store) ResumeGrant(ctx context.Context, ownerID, viewerID string, now time.Time) (social.Grant, error) {
	if ownerID == viewerID {
		return social.Grant{}, social.ErrInvalidInput
	}
	now = now.UTC()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return social.Grant{}, err
	}
	defer tx.Rollback(ctx)
	var friendshipStatus string
	err = tx.QueryRow(ctx, `
		SELECT status FROM friendships WHERE pair_key=$1 FOR UPDATE`,
		friendshipPairKey(ownerID, viewerID),
	).Scan(&friendshipStatus)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && friendshipStatus != social.FriendshipAccepted) {
		return social.Grant{}, social.ErrConflict
	}
	if err != nil {
		return social.Grant{}, err
	}
	if err = lockActiveUsers(ctx, tx, ownerID, viewerID); err != nil {
		return social.Grant{}, err
	}
	var grant social.Grant
	var grantID string
	err = tx.QueryRow(ctx, `
		SELECT g.id::text, g.status, g.revision,
		       g.can_view_latest, g.can_view_battery, g.can_view_history,
		       g.can_receive_geofence, g.can_view_place, viewer.display_name
		FROM sharing_grants g
		JOIN users viewer ON viewer.id=g.viewer_id
		WHERE g.owner_id=$1::uuid AND g.viewer_id=$2::uuid
		FOR UPDATE OF g`, ownerID, viewerID,
	).Scan(
		&grantID, &grant.Status, &grant.Revision,
		&grant.CanViewLatest, &grant.CanViewBattery, &grant.CanViewHistory,
		&grant.CanReceiveGeofence, &grant.CanViewPlace, &grant.ViewerDisplayName,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return social.Grant{}, social.ErrNotFound
	}
	if err != nil {
		return social.Grant{}, err
	}
	if grant.Status != social.GrantPaused {
		return social.Grant{}, social.ErrConflict
	}
	grant.Revision++
	if _, err = tx.Exec(ctx, `
		UPDATE sharing_grants
		SET status='active', pause_reason=NULL, revision=$3, updated_at=$4
		WHERE id=$1::uuid AND owner_id=$2::uuid`,
		grantID, ownerID, grant.Revision, now,
	); err != nil {
		return social.Grant{}, err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO sharing_grant_events
			(grant_id, owner_id, viewer_id, actor_id, action, revision, occurred_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $2::uuid, 'resumed', $4, $5)`,
		grantID, ownerID, viewerID, grant.Revision, now,
	); err != nil {
		return social.Grant{}, err
	}
	// Geofence subscriptions disabled by the pause stay disabled; the viewer
	// subscribes again if the grant still allows it.
	if err = insertRealtimeOutbox(ctx, tx, "location.changed", ownerID, nil, nil, now); err != nil {
		return social.Grant{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return social.Grant{}, err
	}
	grant.OwnerID = ownerID
	grant.ViewerID = viewerID
	grant.Status = social.GrantActive
	return grant, nil
}

func (s Store) RevokeGrant(ctx context.Context, ownerID, viewerID string, now time.Time) (bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var grantID string
	var revision int64
	err = tx.QueryRow(ctx, `
		UPDATE sharing_grants
		SET status='revoked', revision=revision+1, updated_at=$3,
		    revoked_at=COALESCE(revoked_at, $3), pause_reason=NULL
		WHERE owner_id=$1::uuid AND viewer_id=$2::uuid AND status IN ('active', 'paused')
		RETURNING id::text, revision`,
		ownerID, viewerID, now.UTC(),
	).Scan(&grantID, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		if err = disableGeofenceSubscriptions(ctx, tx, ownerID, viewerID, now); err != nil {
			return false, err
		}
		return false, tx.Commit(ctx)
	}
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO sharing_grant_events
			(grant_id, owner_id, viewer_id, actor_id, action, revision, occurred_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $2::uuid, 'revoked', $4, $5)`,
		grantID, ownerID, viewerID, revision, now.UTC(),
	); err != nil {
		return false, err
	}
	if err = disableGeofenceSubscriptions(ctx, tx, ownerID, viewerID, now); err != nil {
		return false, err
	}
	if err = insertRealtimeOutbox(ctx, tx, "sharing.revoked", ownerID, &viewerID, &revision, now); err != nil {
		return false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func (s Store) CanViewLatest(ctx context.Context, viewerID, ownerID string) (bool, error) {
	var allowed bool
	err := s.Pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM sharing_grants g
			JOIN users owner ON owner.id=g.owner_id AND owner.status='active'
			JOIN users viewer ON viewer.id=g.viewer_id AND viewer.status='active'
			JOIN friendships f ON f.status='accepted'
			  AND ((f.requester_id=g.owner_id AND f.addressee_id=g.viewer_id) OR
			       (f.requester_id=g.viewer_id AND f.addressee_id=g.owner_id))
			WHERE g.owner_id=$2::uuid AND g.viewer_id=$1::uuid
			  AND g.status='active' AND g.can_view_latest AND g.revoked_at IS NULL
		)`, viewerID, ownerID,
	).Scan(&allowed)
	return allowed, err
}
