-- Idempotent: every statement can run again on an existing database.

CREATE TABLE IF NOT EXISTS firms (
    id            INTEGER PRIMARY KEY,
    name          TEXT    NOT NULL,
    balance_cents BIGINT  NOT NULL CHECK (balance_cents >= 0),
    uuid          TEXT    NOT NULL UNIQUE
);

CREATE TABLE IF NOT EXISTS payments (
    id             BIGINT  GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    payer_firm_id  INTEGER     NOT NULL REFERENCES firms (id),
    payee_firm_id  INTEGER     NOT NULL REFERENCES firms (id),
    amount_cents   BIGINT      NOT NULL CHECK (amount_cents > 0),
    description    TEXT        NOT NULL CHECK (char_length(description) <= 500),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (payer_firm_id <> payee_firm_id)
);

-- ON CONFLICT keeps existing rows (and their balances) untouched on restart.
INSERT INTO firms (id, name, balance_cents, uuid) VALUES
    (1, 'Pinecrest CPA Group', 5000000, '3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41'),
    (2, 'Lopez Bookkeeping',     50000, '8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10'),
    (3, 'Nair Tax Services',    200000, 'e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25')
ON CONFLICT (id) DO NOTHING;
