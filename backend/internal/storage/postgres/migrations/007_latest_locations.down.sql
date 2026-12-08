DROP TABLE IF EXISTS location_ingest_dedup;
DROP TABLE IF EXISTS latest_locations;
ALTER TABLE devices DROP COLUMN IF EXISTS last_location_ingest_at;
