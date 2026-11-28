-- +goose Up
-- Раунды/категории как отдельная сущность между игрой и вопросами.
-- Удаление везде RESTRICT: вложенное содержимое удаляется явно в usecase,
-- случайный DELETE не сносит чужие данные.
CREATE TABLE rounds (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    quiz_id uuid NOT NULL REFERENCES quizzes (id) ON DELETE RESTRICT,
    title text NOT NULL,
    position integer NOT NULL,
    mechanic text NOT NULL DEFAULT 'standard',
    config jsonb NOT NULL DEFAULT '{}'::jsonb,
    CONSTRAINT rounds_quiz_position_key UNIQUE (quiz_id, position),
    CONSTRAINT rounds_title_check CHECK (char_length(title) BETWEEN 1 AND 100),
    CONSTRAINT rounds_position_check CHECK (position > 0),
    CONSTRAINT rounds_mechanic_check CHECK (mechanic IN ('standard', 'matching', 'blitz', 'board_column'))
);

CREATE INDEX rounds_quiz_id_idx ON rounds (quiz_id);

-- Раунды из существующих строковых категорий вопросов.
-- Пустая категория превращается в раунд "Раунд 1".
INSERT INTO rounds (quiz_id, title, position, mechanic)
SELECT src.quiz_id,
       src.title,
       ROW_NUMBER() OVER (PARTITION BY src.quiz_id ORDER BY src.first_position),
       src.mechanic
FROM (
    SELECT q.quiz_id,
           CASE WHEN q.category = '' THEN 'Раунд 1' ELSE q.category END AS title,
           MIN(q.position) AS first_position,
           CASE WHEN z.game_type = 'jeopardy' THEN 'board_column' ELSE 'standard' END AS mechanic
    FROM questions q
    JOIN quizzes z ON z.id = q.quiz_id
    GROUP BY q.quiz_id, q.category, z.game_type
) AS src;

ALTER TABLE questions
    ADD COLUMN round_id uuid REFERENCES rounds (id) ON DELETE RESTRICT;

UPDATE questions q
SET round_id = r.id
FROM rounds r
WHERE r.quiz_id = q.quiz_id
  AND r.title = CASE WHEN q.category = '' THEN 'Раунд 1' ELSE q.category END;

ALTER TABLE questions ALTER COLUMN round_id SET NOT NULL;

-- Позиции вопросов теперь уникальны внутри раунда, перенумеровываем.
ALTER TABLE questions DROP CONSTRAINT questions_quiz_position_key;

WITH numbered AS (
    SELECT id, ROW_NUMBER() OVER (PARTITION BY round_id ORDER BY position, id) AS pos
    FROM questions
)
UPDATE questions q SET position = n.pos FROM numbered n WHERE q.id = n.id;

ALTER TABLE questions
    ADD CONSTRAINT questions_round_position_key UNIQUE (round_id, position);

ALTER TABLE questions DROP COLUMN category;

-- Удаление вопросов при удалении игры — тоже явное, без каскада со стороны БД.
ALTER TABLE questions DROP CONSTRAINT questions_quiz_id_fkey;
ALTER TABLE questions
    ADD CONSTRAINT questions_quiz_id_fkey FOREIGN KEY (quiz_id) REFERENCES quizzes (id) ON DELETE RESTRICT;

-- Модерация: новый тип поля для названий раундов.
ALTER TABLE moderation_flags DROP CONSTRAINT moderation_flags_field_check;
ALTER TABLE moderation_flags
    ADD CONSTRAINT moderation_flags_field_check CHECK (field IN ('quiz_title', 'quiz_description', 'question_text', 'question_category', 'round_title', 'option_text', 'text_answer'));

-- +goose Down
ALTER TABLE moderation_flags DROP CONSTRAINT moderation_flags_field_check;
ALTER TABLE moderation_flags
    ADD CONSTRAINT moderation_flags_field_check CHECK (field IN ('quiz_title', 'quiz_description', 'question_text', 'question_category', 'option_text', 'text_answer'));

ALTER TABLE questions
    ADD COLUMN category text NOT NULL DEFAULT ''
        CONSTRAINT questions_category_len CHECK (char_length(category) <= 100);

UPDATE questions q SET category = r.title FROM rounds r WHERE r.id = q.round_id;

ALTER TABLE questions DROP CONSTRAINT questions_round_position_key;

WITH numbered AS (
    SELECT q.id, ROW_NUMBER() OVER (PARTITION BY q.quiz_id ORDER BY r.position, q.position, q.id) AS pos
    FROM questions q
    JOIN rounds r ON r.id = q.round_id
)
UPDATE questions q SET position = n.pos FROM numbered n WHERE q.id = n.id;

ALTER TABLE questions
    ADD CONSTRAINT questions_quiz_position_key UNIQUE (quiz_id, position);

ALTER TABLE questions DROP COLUMN round_id;

DROP TABLE rounds;

ALTER TABLE questions DROP CONSTRAINT questions_quiz_id_fkey;
ALTER TABLE questions
    ADD CONSTRAINT questions_quiz_id_fkey FOREIGN KEY (quiz_id) REFERENCES quizzes (id) ON DELETE CASCADE;
