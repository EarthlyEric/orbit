CREATE TABLE push_subscriptions (
    device_id uuid PRIMARY KEY,
    user_id uuid NOT NULL,
    endpoint text NOT NULL CHECK (length(btrim(endpoint)) BETWEEN 1 AND 1000),
    p256dh text NOT NULL CHECK (length(p256dh) BETWEEN 40 AND 200),
    auth text NOT NULL CHECK (length(auth) BETWEEN 16 AND 100),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (device_id, user_id)
        REFERENCES devices(id, user_id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX push_subscriptions_endpoint_idx
    ON push_subscriptions (endpoint);
CREATE INDEX push_subscriptions_user_id_idx
    ON push_subscriptions (user_id);
