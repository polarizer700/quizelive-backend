-- +goose Up
-- Дедлайн на исправление: 24 часа с момента создания флага.
ALTER TABLE moderation_flags
    ADD COLUMN fix_deadline timestamptz NOT NULL DEFAULT (now() + interval '24 hours');

-- Существующие флаги получают дедлайн от даты своего создания.
UPDATE moderation_flags
SET fix_deadline = created_at + interval '24 hours';

-- Вопросы с просроченным дедлайном скрываются: не видны владельцу и не
-- редактируются, пока администратор не вернёт их через модерацию.
ALTER TABLE questions
    ADD COLUMN moderation_hidden_at timestamptz;

-- +goose Down
ALTER TABLE questions
    DROP COLUMN moderation_hidden_at;

ALTER TABLE moderation_flags
    DROP COLUMN fix_deadline;
