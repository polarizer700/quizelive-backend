-- +goose Up
CREATE TABLE stop_words (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    word text NOT NULL,
    created_by uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT stop_words_word_key UNIQUE (word),
    CONSTRAINT stop_words_word_check CHECK (char_length(word) BETWEEN 2 AND 100)
);

CREATE TABLE moderation_flags (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    stop_word_id uuid NOT NULL REFERENCES stop_words (id) ON DELETE CASCADE,
    quiz_id uuid NOT NULL REFERENCES quizzes (id) ON DELETE CASCADE,
    question_id uuid REFERENCES questions (id) ON DELETE CASCADE,
    field text NOT NULL,
    excerpt text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'open',
    created_at timestamptz NOT NULL DEFAULT now(),
    resolved_at timestamptz,
    resolved_by uuid REFERENCES users (id) ON DELETE SET NULL,
    CONSTRAINT moderation_flags_field_check CHECK (field IN ('quiz_title', 'quiz_description', 'question_text', 'question_category', 'option_text', 'text_answer')),
    CONSTRAINT moderation_flags_status_check CHECK (status IN ('open', 'reviewed', 'dismissed')),
    CONSTRAINT moderation_flags_excerpt_check CHECK (char_length(excerpt) <= 500)
);

-- Дедупликация совпадений: одна пара (слово, поле объекта) — один флаг.
-- question_id nullable, поэтому уникальность через COALESCE-индекс.
CREATE UNIQUE INDEX moderation_flags_dedup_idx
    ON moderation_flags (stop_word_id, quiz_id, COALESCE(question_id, '00000000-0000-0000-0000-000000000000'::uuid), field);

CREATE INDEX moderation_flags_status_idx ON moderation_flags (status);

-- +goose Down
DROP TABLE IF EXISTS moderation_flags;
DROP TABLE IF EXISTS stop_words;
