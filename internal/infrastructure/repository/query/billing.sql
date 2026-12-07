-- name: CreatePendingOrder :one
INSERT INTO billing_orders (user_id, quiz_id, title_snapshot, amount_kopecks, source)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id, quiz_id) WHERE status = 'pending' DO NOTHING
RETURNING id, invoice_id, user_id, quiz_id, title_snapshot, amount_kopecks, status, source, provider, created_at, paid_at;

-- name: GetPendingOrder :one
SELECT id, invoice_id, user_id, quiz_id, title_snapshot, amount_kopecks, status, source, provider, created_at, paid_at
FROM billing_orders
WHERE user_id = $1 AND quiz_id = $2 AND status = 'pending';

-- name: GetBillingOrder :one
SELECT id, invoice_id, user_id, quiz_id, title_snapshot, amount_kopecks, status, source, provider, created_at, paid_at
FROM billing_orders
WHERE id = $1 AND user_id = $2;

-- name: GetBillingOrderByInvoice :one
SELECT id, invoice_id, user_id, quiz_id, title_snapshot, amount_kopecks, status, source, provider, created_at, paid_at
FROM billing_orders
WHERE invoice_id = $1;

-- name: LockBillingOrderByInvoice :one
SELECT id, invoice_id, user_id, quiz_id, title_snapshot, amount_kopecks, status, source, provider, created_at, paid_at
FROM billing_orders
WHERE invoice_id = $1
FOR UPDATE;

-- name: MarkBillingOrderPaid :one
UPDATE billing_orders
SET status = 'paid', paid_at = now()
WHERE invoice_id = $1
RETURNING id, invoice_id, user_id, quiz_id, title_snapshot, amount_kopecks, status, source, provider, created_at, paid_at;

-- name: InsertBillingEvent :exec
INSERT INTO billing_events (invoice_id) VALUES ($1);

-- name: GrantGameEntitlement :exec
INSERT INTO billing_entitlements (user_id, quiz_id, order_id)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, quiz_id) DO NOTHING;

-- name: HasGameEntitlement :one
SELECT EXISTS (
    SELECT 1 FROM billing_entitlements WHERE user_id = $1 AND quiz_id = $2
);

-- name: ListPurchasedGames :many
SELECT q.id, q.title, q.description, q.owner_id, q.game_type, q.created_at, q.price_kopecks,
       (SELECT COUNT(*) FROM questions WHERE quiz_id = q.id)::bigint AS questions_count
FROM billing_entitlements e
JOIN quizzes q ON q.id = e.quiz_id
WHERE e.user_id = $1 AND q.status = 'published'
ORDER BY e.created_at DESC;
