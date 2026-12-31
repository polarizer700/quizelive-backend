-- +goose Up
CREATE TABLE support_tickets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    subject text NOT NULL,
    status text NOT NULL DEFAULT 'open',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT support_tickets_status_check CHECK (status IN ('open', 'closed')),
    CONSTRAINT support_tickets_subject_length CHECK (char_length(subject) BETWEEN 3 AND 200)
);

CREATE INDEX support_tickets_user_idx ON support_tickets (user_id, updated_at DESC);
CREATE INDEX support_tickets_updated_idx ON support_tickets (updated_at DESC);

CREATE TABLE support_messages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ticket_id uuid NOT NULL REFERENCES support_tickets (id) ON DELETE CASCADE,
    author text NOT NULL,
    author_name text NOT NULL DEFAULT '',
    body text NOT NULL,
    telegram_message_id bigint UNIQUE,
    telegram_update_id bigint UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT support_messages_author_check CHECK (author IN ('user', 'support')),
    CONSTRAINT support_messages_body_length CHECK (char_length(body) BETWEEN 1 AND 5000)
);

CREATE INDEX support_messages_ticket_idx ON support_messages (ticket_id, created_at, id);

ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN ('moderation_flag', 'support_reply'));

-- +goose Down
DELETE FROM notifications WHERE type = 'support_reply';
ALTER TABLE notifications DROP CONSTRAINT notifications_type_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_type_check CHECK (type IN ('moderation_flag'));
DROP TABLE IF EXISTS support_messages;
DROP TABLE IF EXISTS support_tickets;
