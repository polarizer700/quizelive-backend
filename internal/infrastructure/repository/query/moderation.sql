-- name: CreateStopWord :one
INSERT INTO stop_words (word, created_by)
VALUES ($1, $2)
RETURNING id, word, created_by, created_at;

-- name: GetStopWord :one
SELECT id, word, created_by, created_at
FROM stop_words
WHERE id = $1;

-- name: ListStopWords :many
SELECT id, word, created_by, created_at
FROM stop_words
WHERE (sqlc.narg('search')::text IS NULL OR word ILIKE '%' || sqlc.narg('search') || '%')
ORDER BY word ASC, id ASC
LIMIT sqlc.arg('row_limit') OFFSET sqlc.arg('row_offset');

-- name: CountStopWords :one
SELECT count(*)::bigint AS total
FROM stop_words
WHERE (sqlc.narg('search')::text IS NULL OR word ILIKE '%' || sqlc.narg('search') || '%');

-- name: DeleteStopWord :exec
DELETE FROM stop_words
WHERE id = $1;

-- name: ListAllStopWords :many
SELECT id, word
FROM stop_words
ORDER BY word;

-- Все тексты, которые проверяет модерация: игры, вопросы, варианты и текстовые ответы.
-- name: ListModerationTexts :many
SELECT q.id AS quiz_id, NULL::uuid AS question_id, 'quiz_title'::text AS field, q.title AS text
FROM quizzes q
UNION ALL
SELECT q.id, NULL::uuid, 'quiz_description', q.description
FROM quizzes q
WHERE q.description <> ''
UNION ALL
SELECT qu.quiz_id, qu.id, 'question_text', qu.text
FROM questions qu
UNION ALL
SELECT r.quiz_id, NULL::uuid, 'round_title', r.title
FROM rounds r
UNION ALL
SELECT qu.quiz_id, qu.id, 'option_text', ao.text
FROM answer_options ao
JOIN questions qu ON qu.id = ao.question_id
UNION ALL
SELECT qu.quiz_id, qu.id, 'text_answer', ta.normalized_value
FROM text_answers ta
JOIN questions qu ON qu.id = ta.question_id;

-- То же самое для одной игры — точечное пересканирование при редактировании.
-- name: ListModerationTextsByQuiz :many
SELECT q.id AS quiz_id, NULL::uuid AS question_id, 'quiz_title'::text AS field, q.title AS text
FROM quizzes q
WHERE q.id = $1
UNION ALL
SELECT q.id, NULL::uuid, 'quiz_description', q.description
FROM quizzes q
WHERE q.id = $1 AND q.description <> ''
UNION ALL
SELECT qu.quiz_id, qu.id, 'question_text', qu.text
FROM questions qu
WHERE qu.quiz_id = $1
UNION ALL
SELECT r.quiz_id, NULL::uuid, 'round_title', r.title
FROM rounds r
WHERE r.quiz_id = $1
UNION ALL
SELECT qu.quiz_id, qu.id, 'option_text', ao.text
FROM answer_options ao
JOIN questions qu ON qu.id = ao.question_id
WHERE qu.quiz_id = $1
UNION ALL
SELECT qu.quiz_id, qu.id, 'text_answer', ta.normalized_value
FROM text_answers ta
JOIN questions qu ON qu.id = ta.question_id
WHERE qu.quiz_id = $1;

-- name: InsertModerationFlagIfAbsent :execrows
INSERT INTO moderation_flags (stop_word_id, quiz_id, question_id, field, excerpt)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (stop_word_id, quiz_id, (COALESCE(question_id, '00000000-0000-0000-0000-000000000000'::uuid)), field) DO NOTHING;

-- Открытые флаги, которые при последнем сканировании больше не совпали, удаляем —
-- значит, редактор поправил текст. Разобранные вручную не трогаем.
-- name: ListOpenModerationFlags :many
SELECT id, stop_word_id, quiz_id, question_id, field
FROM moderation_flags
WHERE status = 'open'
  AND (sqlc.narg('quiz_id')::uuid IS NULL OR quiz_id = sqlc.narg('quiz_id'));

-- name: DeleteModerationFlags :exec
DELETE FROM moderation_flags
WHERE id = ANY(sqlc.arg('ids')::uuid[]);

-- name: CountOpenModerationFlags :one
SELECT count(*)::bigint AS total
FROM moderation_flags
WHERE status = 'open';

-- name: ListModerationFlags :many
SELECT f.id, f.field, f.excerpt, f.status, f.created_at, f.resolved_at, f.fix_deadline,
       sw.word AS stop_word,
       q.id AS quiz_id, q.title AS quiz_title,
       f.question_id,
       (qu.moderation_hidden_at IS NOT NULL)::bool AS question_hidden
FROM moderation_flags f
JOIN stop_words sw ON sw.id = f.stop_word_id
JOIN quizzes q ON q.id = f.quiz_id
LEFT JOIN questions qu ON qu.id = f.question_id
WHERE (cardinality(sqlc.arg('statuses')::text[]) = 0 OR f.status = ANY(sqlc.arg('statuses')::text[]))
ORDER BY f.created_at DESC, f.id DESC
LIMIT sqlc.arg('row_limit') OFFSET sqlc.arg('row_offset');

-- name: CountModerationFlags :one
SELECT count(*)::bigint AS total
FROM moderation_flags f
WHERE (cardinality(sqlc.arg('statuses')::text[]) = 0 OR f.status = ANY(sqlc.arg('statuses')::text[]));

-- name: ResolveModerationFlag :one
UPDATE moderation_flags
SET status = $2,
    resolved_at = CASE WHEN $2 = 'open' THEN NULL ELSE now() END,
    resolved_by = CASE WHEN $2 = 'open' THEN NULL ELSE sqlc.narg('resolved_by')::uuid END
WHERE id = $1
RETURNING id, stop_word_id, quiz_id, question_id, field, excerpt, status, created_at, resolved_at, resolved_by, fix_deadline;

-- Открытые флаги игры для владельца: где нарушение и сколько осталось на исправление.
-- name: ListOpenModerationFlagsByQuiz :many
SELECT f.id, sw.word AS stop_word, f.field, f.excerpt, f.question_id, f.fix_deadline
FROM moderation_flags f
JOIN stop_words sw ON sw.id = f.stop_word_id
WHERE f.quiz_id = $1 AND f.status = 'open'
ORDER BY f.created_at, f.id;

-- Просроченные открытые флаги по вопросам, которые ещё не скрыты.
-- name: ListExpiredQuestionFlags :many
SELECT f.id, f.quiz_id, f.question_id
FROM moderation_flags f
JOIN questions q ON q.id = f.question_id
WHERE f.status = 'open'
  AND f.question_id IS NOT NULL
  AND f.fix_deadline <= now()
  AND q.moderation_hidden_at IS NULL;

-- name: HideQuestionsByModeration :exec
UPDATE questions
SET moderation_hidden_at = now()
WHERE id = ANY(sqlc.arg('ids')::uuid[])
  AND moderation_hidden_at IS NULL;

-- Возврат вопроса после обращения в поддержку: снимает скрытие.
-- name: UnhideQuestionByModeration :one
UPDATE questions
SET moderation_hidden_at = NULL
WHERE id = $1
  AND moderation_hidden_at IS NOT NULL
RETURNING id, quiz_id;

-- Возвращённому вопросу даём новый дедлайн на его открытых флагах —
-- иначе ближайшая эскалация скроет его повторно.
-- name: ResetOpenFlagDeadlinesByQuestion :exec
UPDATE moderation_flags
SET fix_deadline = now() + interval '24 hours'
WHERE question_id = $1 AND status = 'open';

-- Владельцы игр для уведомлений о новых флагах модерации.
-- name: ListQuizOwners :many
SELECT id, title, owner_id, status
FROM quizzes
WHERE id = ANY(sqlc.arg('ids')::uuid[]);

-- Открытые флаги конкретной игры — проверка перед публикацией.
-- name: CountOpenModerationFlagsByQuiz :one
SELECT count(*)::bigint AS total
FROM moderation_flags
WHERE quiz_id = $1 AND status = 'open';

-- Блокировка: опубликованные игры со свежими флагами снимаем с публикации.
-- Возвращает только те, что реально были опубликованы.
-- name: UnpublishQuizzes :many
UPDATE quizzes
SET status = 'draft', updated_at = now()
WHERE id = ANY(sqlc.arg('ids')::uuid[]) AND status = 'published'
RETURNING id;
