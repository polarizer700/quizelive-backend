-- name: CreateSupportTicket :one
INSERT INTO support_tickets (user_id, subject)
VALUES ($1, $2)
RETURNING id, user_id, subject, status, created_at, updated_at;

-- name: GetSupportTicket :one
SELECT t.id, t.user_id, u.email AS user_email, t.subject, t.status, t.created_at, t.updated_at
FROM support_tickets t
JOIN users u ON u.id = t.user_id
WHERE t.id = $1;

-- name: GetSupportTicketByTelegramMessageID :one
SELECT t.id, t.user_id, u.email AS user_email, t.subject, t.status, t.created_at, t.updated_at
FROM support_messages m
JOIN support_tickets t ON t.id = m.ticket_id
JOIN users u ON u.id = t.user_id
WHERE m.telegram_message_id = $1;

-- name: ListSupportTickets :many
SELECT t.id, t.user_id, u.email AS user_email, t.subject, t.status, t.created_at, t.updated_at
FROM support_tickets t
JOIN users u ON u.id = t.user_id
WHERE (sqlc.narg('user_id')::uuid IS NULL OR t.user_id = sqlc.narg('user_id'))
ORDER BY t.updated_at DESC, t.id DESC
LIMIT sqlc.arg('row_limit') OFFSET sqlc.arg('row_offset');

-- name: CountSupportTickets :one
SELECT count(*)::bigint AS total
FROM support_tickets
WHERE (sqlc.narg('user_id')::uuid IS NULL OR user_id = sqlc.narg('user_id'));

-- name: UpdateSupportTicketStatus :one
UPDATE support_tickets
SET status = $2, updated_at = now()
WHERE id = $1
RETURNING id, user_id, subject, status, created_at, updated_at;

-- name: TouchSupportTicket :exec
UPDATE support_tickets
SET updated_at = now()
WHERE id = $1;

-- name: CreateSupportMessage :one
INSERT INTO support_messages (ticket_id, author, author_name, body, telegram_message_id, telegram_update_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, ticket_id, author, author_name, body, telegram_message_id, telegram_update_id, created_at;

-- name: ListSupportMessages :many
SELECT id, ticket_id, author, author_name, body, telegram_message_id, telegram_update_id, created_at
FROM support_messages
WHERE ticket_id = $1
ORDER BY created_at, id;

-- name: SetSupportMessageTelegramID :exec
UPDATE support_messages
SET telegram_message_id = $2
WHERE id = $1;
