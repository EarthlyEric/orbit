CREATE EXTENSION IF NOT EXISTS postgis;
CREATE TABLE server_instance (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    instance_id uuid NOT NULL UNIQUE DEFAULT gen_random_uuid(),
    created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO server_instance (singleton) VALUES (true);
