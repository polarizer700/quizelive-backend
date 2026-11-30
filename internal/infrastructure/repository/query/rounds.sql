-- name: CreateRound :one
INSERT INTO rounds (quiz_id, title, position, mechanic, config)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, quiz_id, title, position, mechanic, config;

-- name: NextRoundPosition :one
SELECT (COALESCE(MAX(position), 0) + 1)::int AS position
FROM rounds
WHERE quiz_id = $1
  AND position > 0;

-- name: GetRound :one
SELECT id, quiz_id, title, position, mechanic, config
FROM rounds
WHERE id = $1
  AND quiz_id = $2;

-- name: ListRoundsByQuiz :many
SELECT r.id, r.quiz_id, r.title, r.position, r.mechanic, r.config,
       (SELECT COUNT(*) FROM questions q WHERE q.round_id = r.id)::bigint AS questions_count
FROM rounds r
WHERE r.quiz_id = $1
  AND r.position > 0
ORDER BY r.position;

-- name: UpdateRound :one
UPDATE rounds
SET title = $3,
    mechanic = $4,
    config = $5
WHERE id = $1
  AND quiz_id = $2
RETURNING id, quiz_id, title, position, mechanic, config;

-- name: DeleteRound :exec
DELETE FROM rounds
WHERE id = $1
  AND quiz_id = $2;

-- name: DeleteQuestionsByRound :exec
DELETE FROM questions
WHERE round_id = $1;

-- name: NegateRoundPositions :exec
UPDATE rounds
SET position = -position
WHERE quiz_id = $1
  AND position > 0;

-- name: SetRoundPosition :exec
UPDATE rounds
SET position = $3
WHERE quiz_id = $1
  AND id = $2;

-- name: ListRoundTitles :many
SELECT DISTINCT title
FROM rounds
WHERE (sqlc.narg('search')::text IS NULL OR title ILIKE '%' || sqlc.narg('search') || '%')
ORDER BY title
LIMIT sqlc.arg('row_limit');

-- name: DeleteRoundsByQuiz :exec
DELETE FROM rounds
WHERE quiz_id = $1;
