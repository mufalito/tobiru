#!/usr/bin/env bash
# Tobiru REST API quickstart examples (requires curl)
# Usage:
#   export TOBIRU_URL="http://localhost:8080"
#   export TOBIRU_API_KEY="sk_test_..."
#   bash examples/curl/quickstart.sh

set -euo pipefail

BASE="${TOBIRU_URL:-http://localhost:8080}"
KEY="${TOBIRU_API_KEY:?Set TOBIRU_API_KEY=sk_test_... before running}"

echo "==> 1. Live USD -> SOL quote (\$25 USD)"
curl -sf "$BASE/v1/quote?token=SOL&usd=25"
echo -e "\n"

echo "==> 2. Create a hybrid \$25 USD invoice (payable via QR/Wallet OR unique deposit address)"
INV_JSON=$(curl -sf -X POST "$BASE/v1/invoices" \
  -H "Authorization: Bearer $KEY" \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: order-$(date +%s)" \
  -d '{
    "token": "USDC",
    "fiat_amount_usd": 25.00,
    "payment_mode": "hybrid",
    "memo": "order-1001",
    "redirect_url": "https://yourstore.com/thank-you?order=1001"
  }')
echo "$INV_JSON"
echo ""

echo "==> 3. Create a reusable Payment Link (\$19 USD, customer picks SOL/USDC/SPL)"
curl -sf -X POST "$BASE/v1/payment_links" \
  -H "Authorization: Bearer $KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Pro Membership",
    "description": "Monthly access",
    "amount_mode": "fixed_usd",
    "fiat_amount_usd": 19.00,
    "payment_mode": "hybrid",
    "redirect_url": "https://yourstore.com/welcome"
  }'
echo -e "\n"

echo "==> 4. List enabled tokens"
curl -sf "$BASE/v1/tokens?enabled=true"
echo -e "\n"

echo "==> 5. Export invoices CSV (first 5 lines)"
curl -sf -H "Authorization: Bearer $KEY" "$BASE/v1/invoices/export.csv" | head -n 5
