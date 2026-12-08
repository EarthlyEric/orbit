DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM users WHERE role = 'owner' AND status = 'active') THEN
        RAISE EXCEPTION 'cannot bootstrap Owner state for an existing Owner';
    END IF;
END;
$$;

CREATE TABLE owner_bootstrap_state (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    initialized_at timestamptz
);
INSERT INTO owner_bootstrap_state (singleton, initialized_at) VALUES (true, NULL);

CREATE TABLE user_mfa_credentials (
    user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE RESTRICT,
    totp_secret_ciphertext bytea NOT NULL CHECK (octet_length(totp_secret_ciphertext) = 48),
    last_used_step bigint NOT NULL CHECK (last_used_step >= 0),
    enrolled_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX users_one_active_owner
    ON users (role)
    WHERE role = 'owner' AND status = 'active';

CREATE FUNCTION orbit_prevent_owner_bootstrap_reset() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'owner bootstrap state cannot be deleted'
            USING ERRCODE = '23514', CONSTRAINT = 'owner_bootstrap_state_immutable';
    END IF;
    IF OLD.initialized_at IS NOT NULL
       AND NEW.initialized_at IS DISTINCT FROM OLD.initialized_at THEN
        RAISE EXCEPTION 'owner bootstrap state cannot be reset'
            USING ERRCODE = '23514', CONSTRAINT = 'owner_bootstrap_state_immutable';
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER owner_bootstrap_state_immutable
    BEFORE UPDATE OR DELETE ON owner_bootstrap_state
    FOR EACH ROW EXECUTE FUNCTION orbit_prevent_owner_bootstrap_reset();

CREATE FUNCTION orbit_require_one_active_owner() RETURNS trigger AS $$
DECLARE
    bootstrap_initialized boolean;
    active_owner_count bigint;
    active_owner_id uuid;
BEGIN
    SELECT initialized_at IS NOT NULL
      INTO bootstrap_initialized
      FROM owner_bootstrap_state
     WHERE singleton = true;
    IF bootstrap_initialized IS NULL THEN
        RAISE EXCEPTION 'owner bootstrap state missing'
            USING ERRCODE = '23514', CONSTRAINT = 'owner_bootstrap_state_present';
    END IF;
    IF bootstrap_initialized THEN
        SELECT count(*) INTO active_owner_count
          FROM users
         WHERE role = 'owner' AND status = 'active';
        IF active_owner_count <> 1 THEN
            RAISE EXCEPTION 'exactly one active Owner is required after bootstrap'
                USING ERRCODE = '23514', CONSTRAINT = 'users_exactly_one_active_owner';
        END IF;
        SELECT id INTO active_owner_id
          FROM users
         WHERE role = 'owner' AND status = 'active';
        IF NOT EXISTS (
            SELECT 1 FROM user_mfa_credentials WHERE user_id = active_owner_id
        ) THEN
            RAISE EXCEPTION 'active Owner must have an enrolled MFA credential'
                USING ERRCODE = '23514', CONSTRAINT = 'active_owner_mfa_required';
        END IF;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE CONSTRAINT TRIGGER users_active_owner_invariant
    AFTER INSERT OR UPDATE OR DELETE ON users
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION orbit_require_one_active_owner();

CREATE CONSTRAINT TRIGGER owner_bootstrap_active_owner_invariant
    AFTER INSERT OR UPDATE OR DELETE ON owner_bootstrap_state
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION orbit_require_one_active_owner();

CREATE CONSTRAINT TRIGGER owner_mfa_credential_invariant
    AFTER INSERT OR UPDATE OR DELETE ON user_mfa_credentials
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION orbit_require_one_active_owner();
