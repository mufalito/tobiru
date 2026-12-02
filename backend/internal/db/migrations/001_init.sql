PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS tokens (
    id TEXT PRIMARY KEY,
    symbol TEXT NOT NULL,
    name TEXT NOT NULL,
    mint_address TEXT NOT NULL UNIQUE,
    decimals INTEGER NOT NULL,
    network TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    price_mint TEXT NOT NULL DEFAULT '',
    fixed_usd_price REAL,
    logo_url TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS payment_links (
    id TEXT PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    amount_mode TEXT NOT NULL,
    amount_atomic INTEGER NOT NULL DEFAULT 0,
    fiat_amount_usd REAL,
    allowed_token_ids TEXT NOT NULL DEFAULT '[]',
    payment_mode TEXT NOT NULL DEFAULT 'hybrid',
    active INTEGER NOT NULL DEFAULT 1,
    redirect_url TEXT NOT NULL DEFAULT '',
    metadata TEXT NOT NULL DEFAULT '{}',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS invoices (
    id TEXT PRIMARY KEY,
    payment_link_id TEXT,
    status TEXT NOT NULL,
    payment_mode TEXT NOT NULL,
    token_id TEXT NOT NULL,
    amount_expected INTEGER NOT NULL,
    amount_received INTEGER NOT NULL DEFAULT 0,
    fiat_amount_usd REAL,
    exchange_rate_usd REAL,
    recipient_address TEXT NOT NULL,
    reference_pubkey TEXT UNIQUE,
    deposit_address TEXT UNIQUE,
    deposit_privkey_enc TEXT NOT NULL DEFAULT '',
    solana_pay_url TEXT NOT NULL DEFAULT '',
    memo TEXT NOT NULL DEFAULT '',
    customer_email TEXT NOT NULL DEFAULT '',
    redirect_url TEXT NOT NULL DEFAULT '',
    metadata TEXT NOT NULL DEFAULT '{}',
    expires_at TEXT NOT NULL,
    paid_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (token_id) REFERENCES tokens(id),
    FOREIGN KEY (payment_link_id) REFERENCES payment_links(id)
);

CREATE INDEX IF NOT EXISTS idx_invoices_status ON invoices(status);
CREATE INDEX IF NOT EXISTS idx_invoices_created_at ON invoices(created_at DESC);

CREATE TABLE IF NOT EXISTS payments (
    id TEXT PRIMARY KEY,
    invoice_id TEXT NOT NULL,
    tx_signature TEXT NOT NULL UNIQUE,
    sender_address TEXT NOT NULL DEFAULT '',
    destination_address TEXT NOT NULL,
    token_id TEXT NOT NULL,
    amount_atomic INTEGER NOT NULL,
    slot INTEGER NOT NULL DEFAULT 0,
    commitment TEXT NOT NULL DEFAULT 'confirmed',
    detection_method TEXT NOT NULL,
    detected_at TEXT NOT NULL,
    FOREIGN KEY (invoice_id) REFERENCES invoices(id),
    FOREIGN KEY (token_id) REFERENCES tokens(id)
);

CREATE INDEX IF NOT EXISTS idx_payments_invoice_id ON payments(invoice_id);

CREATE TABLE IF NOT EXISTS sweep_jobs (
    id TEXT PRIMARY KEY,
    invoice_id TEXT NOT NULL,
    deposit_address TEXT NOT NULL,
    token_id TEXT NOT NULL,
    amount_atomic INTEGER NOT NULL,
    status TEXT NOT NULL,
    tx_signature TEXT NOT NULL DEFAULT '',
    attempts INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    next_attempt_at TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (invoice_id) REFERENCES invoices(id),
    FOREIGN KEY (token_id) REFERENCES tokens(id)
);

CREATE INDEX IF NOT EXISTS idx_sweep_jobs_status ON sweep_jobs(status, next_attempt_at);

CREATE TABLE IF NOT EXISTS webhook_endpoints (
    id TEXT PRIMARY KEY,
    url TEXT NOT NULL,
    secret TEXT NOT NULL,
    events TEXT NOT NULL DEFAULT '["*"]',
    enabled INTEGER NOT NULL DEFAULT 1,
    description TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS webhook_deliveries (
    id TEXT PRIMARY KEY,
    endpoint_id TEXT NOT NULL,
    event_id TEXT NOT NULL,
    event_type TEXT NOT NULL,
    payload TEXT NOT NULL,
    status TEXT NOT NULL,
    http_status INTEGER NOT NULL DEFAULT 0,
    response_body TEXT NOT NULL DEFAULT '',
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (endpoint_id) REFERENCES webhook_endpoints(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_pending ON webhook_deliveries(status, next_attempt_at);
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_endpoint ON webhook_deliveries(endpoint_id, created_at DESC);

CREATE TABLE IF NOT EXISTS api_keys (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    prefix TEXT NOT NULL,
    key_hash TEXT NOT NULL UNIQUE,
    role TEXT NOT NULL DEFAULT 'admin',
    active INTEGER NOT NULL DEFAULT 1,
    last_used_at TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS idempotency_keys (
    key TEXT PRIMARY KEY,
    method TEXT NOT NULL,
    path TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    response_status INTEGER NOT NULL,
    response_body TEXT NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
);
