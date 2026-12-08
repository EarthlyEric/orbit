-- v0.4 M1 FRIEND-01/SHARE-01: explicit, revocable social graph and sharing grants.
-- No coordinates are stored in these tables. Sharing is opt-in per owner/viewer.
CREATE TABLE friendships (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    requester_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    addressee_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    -- Canonical pair key prevents duplicate forward/reverse invitations.
    pair_key text NOT NULL UNIQUE CHECK (length(pair_key) = 73),
    status text NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'accepted', 'declined', 'blocked', 'removed')),
    blocked_by uuid REFERENCES users(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (requester_id <> addressee_id),
    CHECK (blocked_by IS NULL OR blocked_by = requester_id OR blocked_by = addressee_id),
    CHECK ((status = 'blocked') = (blocked_by IS NOT NULL))
);

CREATE INDEX friendships_requester_idx ON friendships (requester_id, updated_at DESC);
CREATE INDEX friendships_addressee_idx ON friendships (addressee_id, updated_at DESC);

CREATE TABLE friendship_events (
    id bigserial PRIMARY KEY,
    friendship_id uuid NOT NULL REFERENCES friendships(id) ON DELETE CASCADE,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    action text NOT NULL
        CHECK (action IN ('invited', 'accepted', 'declined', 'blocked', 'removed')),
    occurred_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX friendship_events_friendship_time_idx
    ON friendship_events (friendship_id, occurred_at DESC);

CREATE TABLE sharing_grants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    viewer_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'revoked')),
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    can_view_latest boolean NOT NULL DEFAULT false,
    can_view_battery boolean NOT NULL DEFAULT false,
    can_view_history boolean NOT NULL DEFAULT false,
    can_receive_geofence boolean NOT NULL DEFAULT false,
    can_view_place boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    revoked_at timestamptz,
    UNIQUE (owner_id, viewer_id),
    CHECK (owner_id <> viewer_id),
    CHECK (NOT can_view_battery OR can_view_latest),
    CHECK (NOT can_view_history OR can_view_latest),
    CHECK (NOT can_receive_geofence OR can_view_latest),
    CHECK (NOT can_view_place OR can_view_latest),
    CHECK (status <> 'active' OR (can_view_latest AND revoked_at IS NULL)),
    CHECK ((status = 'revoked') = (revoked_at IS NOT NULL))
);

CREATE INDEX sharing_grants_viewer_idx ON sharing_grants (viewer_id, status);

CREATE TABLE sharing_grant_events (
    id bigserial PRIMARY KEY,
    grant_id uuid NOT NULL REFERENCES sharing_grants(id) ON DELETE CASCADE,
    owner_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    viewer_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    actor_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    action text NOT NULL
        CHECK (action IN ('granted', 'updated', 'revoked', 'friendship_removed')),
    revision bigint NOT NULL CHECK (revision >= 0),
    occurred_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sharing_grant_events_grant_time_idx
    ON sharing_grant_events (grant_id, occurred_at DESC);
CREATE INDEX sharing_grant_events_owner_time_idx
    ON sharing_grant_events (owner_id, occurred_at DESC);
