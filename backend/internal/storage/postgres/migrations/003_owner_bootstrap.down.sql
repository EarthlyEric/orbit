DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM owner_bootstrap_state
        WHERE initialized_at IS NOT NULL
    ) THEN
        RAISE EXCEPTION 'cannot roll back Owner bootstrap after initialization';
    END IF;
END;
$$;

DROP TRIGGER IF EXISTS owner_mfa_credential_invariant ON user_mfa_credentials;
DROP TRIGGER IF EXISTS owner_bootstrap_active_owner_invariant ON owner_bootstrap_state;
DROP TRIGGER IF EXISTS users_active_owner_invariant ON users;
DROP TRIGGER IF EXISTS owner_bootstrap_state_immutable ON owner_bootstrap_state;
DROP FUNCTION IF EXISTS orbit_require_one_active_owner();
DROP FUNCTION IF EXISTS orbit_prevent_owner_bootstrap_reset();
DROP TABLE IF EXISTS user_mfa_credentials;
DROP TABLE IF EXISTS owner_bootstrap_state;
DROP INDEX IF EXISTS users_one_active_owner;
