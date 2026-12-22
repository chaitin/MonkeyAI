CREATE TABLE IF NOT EXISTS notifications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    kind text NOT NULL CHECK (kind IN ('announcement', 'approval', 'feedback')),
    source_id uuid,
    actor_id uuid NOT NULL REFERENCES users (id),
    idempotency_key text,
    request_hash text,
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 100),
    content text NOT NULL CHECK (char_length(content) BETWEEN 1 AND 5000),
    created_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    CONSTRAINT notifications_source_check CHECK (
        (kind = 'announcement' AND source_id IS NULL
         AND idempotency_key IS NOT NULL AND btrim(idempotency_key) <> ''
         AND request_hash IS NOT NULL AND request_hash <> '')
        OR (kind <> 'announcement' AND source_id IS NOT NULL
            AND idempotency_key IS NULL AND request_hash IS NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS notifications_publication_key ON notifications (actor_id, idempotency_key)
    WHERE kind = 'announcement';
CREATE UNIQUE INDEX IF NOT EXISTS notifications_approval_key ON notifications (source_id)
    WHERE kind = 'approval';
CREATE INDEX IF NOT EXISTS notifications_by_kind ON notifications (kind, created_at DESC, id DESC)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS notifications_by_time ON notifications (created_at DESC, id DESC)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS notification_recipients (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    notification_id uuid NOT NULL REFERENCES notifications (id),
    user_id uuid NOT NULL REFERENCES users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz,
    UNIQUE (notification_id, user_id)
);

CREATE INDEX IF NOT EXISTS notification_recipients_by_user ON notification_recipients (user_id, notification_id);
CREATE INDEX IF NOT EXISTS notification_recipients_by_message ON notification_recipients (notification_id, id);
