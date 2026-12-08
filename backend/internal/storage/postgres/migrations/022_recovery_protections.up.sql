-- ADR 0030 §5 (ACCOUNT-05): post-recovery protections shared by the recovery
-- code (§2), administrator code (§3) and host CLI (§4) paths.

-- Start of the 24 h cooldown. NULL for accounts that never recovered.
ALTER TABLE users ADD COLUMN recovered_at timestamptz;

-- Why a session was revoked, so a revoked client can be told
-- 401 SESSION_REVOKED (reason password_reset). Only that reason is stored;
-- every other revocation keeps the generic 401 UNAUTHORIZED.
ALTER TABLE sessions ADD COLUMN revoked_reason text;
ALTER TABLE sessions
    ADD CONSTRAINT sessions_revoked_reason_check
    CHECK (revoked_reason IS NULL
           OR (revoked_reason IN ('password_reset') AND revoked_at IS NOT NULL));

-- Inbox notifications without location or Place data:
--   password_reset                the account itself (wakes its devices)
--   viewer_password_reset         a sharer whose grant stays active
--   viewer_password_reset_paused  a sharer whose grant was paused (§3)
-- reference_id is the sharing grant for the two viewer_* kinds.
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
-- The unnamed content CHECK of migration 012 is notifications_check1
-- (notifications_check is expires_at > created_at).
ALTER TABLE notifications DROP CONSTRAINT notifications_check1;
ALTER TABLE notifications
    ADD CONSTRAINT notifications_kind_check CHECK (kind IN (
        'geofence_entered', 'geofence_exited', 'sos', 'quick_message',
        'password_reset', 'viewer_password_reset', 'viewer_password_reset_paused'
    ));
ALTER TABLE notifications
    ADD CONSTRAINT notifications_content_check CHECK (
        (kind IN ('geofence_entered', 'geofence_exited')
            AND place_alias IS NOT NULL AND message_key IS NULL AND reference_id IS NOT NULL)
        OR
        (kind IN ('sos', 'quick_message')
            AND place_alias IS NULL AND message_key IS NOT NULL)
        OR
        (kind = 'password_reset'
            AND place_alias IS NULL AND message_key IS NULL AND reference_id IS NULL)
        OR
        (kind IN ('viewer_password_reset', 'viewer_password_reset_paused')
            AND place_alias IS NULL AND message_key IS NULL AND reference_id IS NOT NULL)
    );

-- The sharer resuming a paused grant (POST /sharing/grants/{viewer_id}/resume).
ALTER TABLE sharing_grant_events DROP CONSTRAINT sharing_grant_events_action_check;
ALTER TABLE sharing_grant_events
    ADD CONSTRAINT sharing_grant_events_action_check
    CHECK (action IN ('granted', 'updated', 'revoked', 'friendship_removed', 'paused', 'resumed'));
