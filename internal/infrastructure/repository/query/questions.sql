-- name: CreateQuestion :one
INSERT INTO questions (quiz_id, round_id, position, type, text, time_limit_sec, points, video_pause_at_sec)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, quiz_id, round_id, position, type, text, time_limit_sec, points, video_pause_at_sec;

-- name: NextQuestionPosition :one
SELECT (COALESCE(MAX(position), 0) + 1)::int AS position
FROM questions
WHERE round_id = $1
  AND position > 0;

-- name: GetQuestion :one
SELECT q.id, q.quiz_id, q.round_id, q.position, q.type, q.text, q.time_limit_sec, q.points, q.video_pause_at_sec,
       r.title AS round_title
FROM questions q
JOIN rounds r ON r.id = q.round_id
WHERE q.id = $1
  AND q.quiz_id = $2
  AND q.moderation_hidden_at IS NULL;

-- name: ListQuestionsByQuiz :many
SELECT q.id, q.quiz_id, q.round_id, q.position, q.type, q.text, q.time_limit_sec, q.points, q.video_pause_at_sec,
       r.title AS round_title
FROM questions q
JOIN rounds r ON r.id = q.round_id
WHERE q.quiz_id = $1
  AND q.position > 0
  AND q.moderation_hidden_at IS NULL
ORDER BY r.position, q.position;

-- name: ListQuestionsByRound :many
SELECT q.id, q.quiz_id, q.round_id, q.position, q.type, q.text, q.time_limit_sec, q.points, q.video_pause_at_sec,
       r.title AS round_title
FROM questions q
JOIN rounds r ON r.id = q.round_id
WHERE q.round_id = $1
  AND q.position > 0
  AND q.moderation_hidden_at IS NULL
ORDER BY q.position;

-- name: UpdateQuestion :one
UPDATE questions
SET type = $2,
    text = $3,
    time_limit_sec = $4,
    points = $5,
    video_pause_at_sec = $6
WHERE id = $1
  AND moderation_hidden_at IS NULL
RETURNING id, quiz_id, round_id, position, type, text, time_limit_sec, points, video_pause_at_sec;

-- name: DeleteQuestion :exec
DELETE FROM questions
WHERE id = $1
  AND quiz_id = $2
  AND moderation_hidden_at IS NULL;

-- name: NegateQuestionPositions :exec
UPDATE questions
SET position = -position
WHERE round_id = $1
  AND position > 0;

-- name: SetQuestionPosition :exec
UPDATE questions
SET position = $3
WHERE round_id = $1
  AND id = $2;

-- name: DeleteOptionsByQuestion :exec
DELETE FROM answer_options
WHERE question_id = $1;

-- name: CreateOption :one
INSERT INTO answer_options (question_id, position, text, is_correct)
VALUES ($1, $2, $3, $4)
RETURNING id, question_id, position, text, is_correct;

-- name: ListOptionsByQuiz :many
SELECT o.id, o.question_id, o.position, o.text, o.is_correct
FROM answer_options o
JOIN questions q ON q.id = o.question_id
WHERE q.quiz_id = $1
ORDER BY o.question_id, o.position;

-- name: DeleteTextAnswersByQuestion :exec
DELETE FROM text_answers
WHERE question_id = $1;

-- name: CreateTextAnswer :exec
INSERT INTO text_answers (question_id, normalized_value)
VALUES ($1, $2);

-- name: ListTextAnswersByQuiz :many
SELECT t.question_id, t.normalized_value
FROM text_answers t
JOIN questions q ON q.id = t.question_id
WHERE q.quiz_id = $1
ORDER BY t.question_id, t.normalized_value;

-- name: DeleteQuestionsByQuiz :exec
DELETE FROM questions
WHERE quiz_id = $1;
