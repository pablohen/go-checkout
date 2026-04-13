CREATE TABLE transactions (
    id UUID PRIMARY KEY,
    description VARCHAR(50) NOT NULL,
    transaction_date DATE NOT NULL,
    amount_usd NUMERIC(19, 4) NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'completed', 'failed')),
    idempotency_key TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX idx_transactions_idempotency_key ON transactions (idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE INDEX idx_transactions_status ON transactions (status);
