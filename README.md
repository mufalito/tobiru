# Tobiru

A self-hosted, open-source Solana payment gateway built in Go and SQLite.

## Features
- **Accept SOL, USDC, and any SPL token** (enable/disable tokens dynamically; auto-fetches SPL decimals from RPC).
- **Hybrid Payment Detection**:
  - **Solana Pay `reference` key** (default, non-custodial): funds land directly in your treasury wallet via QR code or Phantom/Solflare wallet button with zero rent or sweep fees.
  - **Unique Deposit Address per invoice**: supports manual copy-paste and exchange withdrawals (Coinbase, Binance, etc.), encrypted at rest with **AES-256-GCM**, plus an **Auto-Sweeper** that forwards SOL and SPL tokens to your treasury (and closes temporary SPL ATAs to reclaim rent).
- **Invoices & Reusable Payment Links**: fixed token amounts, live USD-to-crypto quotes (via Jupiter Price API v3 + CoinGecko fallback), or open-amount links.
- **Production Webhooks**: HMAC-SHA256 signed (`X-Webhook-Signature: t=<ts>,v1=<hex>`), exponential backoff retries, delivery logs, and a one-click test event trigger.
- **Developer DX**: Stripe-style `/v1/*` REST API, `sk_test_`/`sk_live_` API keys, `Idempotency-Key` support on POST endpoints, and real-time **Server-Sent Events (SSE)** on checkout pages.
- **Decoupled Frontend**: Zero-build modular HTML/CSS/JS in `frontend/` (Hosted Checkout + Merchant Dashboard) — serve via Go or host statically anywhere.

## Quick Start

```bash
cp .env.example .env
make run
```

On first startup (Devnet by default), the gateway auto-generates a local test treasury wallet, seeds **SOL** and **Devnet USDC**, and prints your initial **Admin API Key** to stdout. Open:
- Merchant Dashboard: `http://localhost:8080/dashboard/`
- Health Check: `http://localhost:8080/health`

## API Quick Reference

```bash
# Create a hybrid $25 USD invoice payable in USDC
curl -X POST http://localhost:8080/v1/invoices \
  -H "Authorization: Bearer sk_test_..." \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: order-1001" \
  -d '{"token":"USDC","fiat_amount_usd":25.00,"payment_mode":"hybrid","memo":"order-1001"}'

# Create a reusable payment link
curl -X POST http://localhost:8080/v1/payment_links \
  -H "Authorization: Bearer sk_test_..." \
  -H "Content-Type: application/json" \
  -d '{"title":"Pro Plan","amount_mode":"fixed_usd","fiat_amount_usd":29.00}'
```

## Verifying Webhook Signatures

Every webhook request includes:
- `X-Webhook-Signature: t=<unix_timestamp>,v1=<hex_hmac_sha256>`
- `X-Webhook-Event: <event_type>`
- `X-Webhook-Delivery-Id: <delivery_id>`

Compute `HMAC-SHA256(webhook_secret, "<timestamp>.<raw_request_body>")` and compare in constant time against `v1`.

## Integration Examples

See the [`examples/`](./examples/) directory for zero-dependency runnable examples:
- [`examples/curl/quickstart.sh`](./examples/curl/quickstart.sh) — Quotes, invoices, payment links, tokens, CSV export.
- [`examples/node/webhook-and-checkout.mjs`](./examples/node/webhook-and-checkout.mjs) — Node.js 18+ invoice creation, HMAC-SHA256 webhook receiver, and return-URL recovery.
- [`examples/python/webhook_and_checkout.py`](./examples/python/webhook_and_checkout.py) — Python 3 stdlib invoice creation and HMAC-SHA256 webhook verification.
- [`examples/go/main.go`](./examples/go/main.go) — Go stdlib invoice creation and webhook signature verification.
- [`examples/html-widget/index.html`](./examples/html-widget/index.html) — Drop-in `<script src=".../widget.js">` modal checkout storefront demo.

## Docker Deployment (with Optional Auto-HTTPS)

```bash
cp .env.example .env
# Local / HTTP on :8080
docker compose up -d --build

# Production VPS with automatic Let's Encrypt HTTPS via Caddy
GATEWAY_DOMAIN=pay.yourdomain.com docker compose --profile https up -d --build
```

## Missed-Webhook Return-URL Recovery

When an invoice has a `redirect_url`, the Hosted Checkout automatically appends `?invoice_id=<id>&status=paid` to the return button. Your storefront's thank-you page can call `GET /v1/checkout/{invoice_id}` as a fallback in case your server was restarting when the webhook fired.

## Project Structure
- `backend/` — Go 1.27 REST API, Solana watcher, auto-sweeper, Jupiter price oracle, webhook dispatcher, SQLite WAL store (`modernc.org/sqlite`).
- `frontend/` — Decoupled zero-build Hosted Checkout (`checkout/`) and Merchant Dashboard (`dashboard/`).
