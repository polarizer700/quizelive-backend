-- name: CreateNotification :one
INSERT INTO notifications (user_id, type, title, body, link)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, user_id, type, title, body, link, read_at, created_at;

-- name: ListNotificationsByUser :many
SELECT id, user_id, type, title, body, link, read_at, created_at
FROM notifications
WHERE user_id = $1
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('row_limit') OFFSET sqlc.arg('row_offset');

-- name: CountNotificationsByUser :one
SELECT count(*)::bigint AS total
FROM notifications
WHERE user_id = $1;

-- name: CountUnreadNotifications :one
SELECT count(*)::bigint AS total
FROM notifications
WHERE user_id = $1 AND read_at IS NULL;

-- name: MarkNotificationRead :exec
UPDATE notifications
SET read_at = now()
WHERE id = $1 AND user_id = $2 AND read_at IS NULL;

-- name: MarkAllNotificationsRead :exec
UPDATE notifications
SET read_at = now()
WHERE user_id = $1 AND read_at IS NULL;
