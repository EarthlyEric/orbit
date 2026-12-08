DROP TABLE IF EXISTS realtime_outbox;
DROP TABLE IF EXISTS realtime_tickets;
ALTER TABLE sessions DROP CONSTRAINT IF EXISTS sessions_id_user_id_key;
