-- name: CreateTransaction :exec
INSERT INTO transactions (id, description, transaction_date, amount_usd, status, idempotency_key)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (id) DO NOTHING;

-- name: GetTransactionByID :one
SELECT id, description, transaction_date, amount_usd, status, idempotency_key, created_at, updated_at
FROM transactions
WHERE id = $1;

-- name: UpdateTransactionStatus :exec
UPDATE transactions
SET status = $2,
    updated_at = now()
WHERE id = $1;

-- name: ListTransactions :many
SELECT id, description, transaction_date, amount_usd, status, idempotency_key, created_at, updated_at
FROM transactions
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CountTransactions :one
SELECT COUNT(*)::bigint AS count FROM transactions;
