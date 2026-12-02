// Zero-dependency Node.js 18+ example for Tobiru:
// 1. Creates a $15 USD invoice via POST /v1/invoices (with Idempotency-Key)
// 2. Starts a local webhook receiver that verifies X-Webhook-Signature (HMAC-SHA256)
// 3. Shows missed-webhook Return-URL recovery via GET /v1/checkout/{id}
//
// Run:
//   TOBIRU_API_KEY=sk_test_... TOBIRU_WEBHOOK_SECRET=whsec_... node examples/node/webhook-and-checkout.mjs

import crypto from "node:crypto";
import http from "node:http";

const TOBIRU_URL = process.env.TOBIRU_URL || "http://localhost:8080";
const API_KEY = process.env.TOBIRU_API_KEY || "";
const WEBHOOK_SECRET = process.env.TOBIRU_WEBHOOK_SECRET || "";

async function createInvoice({ orderId, usdAmount, token = "USDC" }) {
  const res = await fetch(`${TOBIRU_URL}/v1/invoices`, {
    method: "POST",
    headers: {
      Authorization: `Bearer ${API_KEY}`,
      "Content-Type": "application/json",
      "Idempotency-Key": `order-${orderId}`,
    },
    body: JSON.stringify({
      token,
      fiat_amount_usd: usdAmount,
      payment_mode: "hybrid",
      memo: `order-${orderId}`,
      redirect_url: `https://yourstore.com/thanks?order=${orderId}`,
    }),
  });
  if (!res.ok) throw new Error(`Tobiru error ${res.status}: ${await res.text()}`);
  return res.json();
}

// Verify X-Webhook-Signature: t=<unix_ts>,v1=<hex_hmac_sha256>
function verifyWebhookSignature(rawBody, header, secret, toleranceSec = 300) {
  if (!header || !secret) return false;
  const parts = Object.fromEntries(header.split(",").map((p) => p.trim().split("=")));
  if (!parts.t || !parts.v1) return false;

  const age = Math.abs(Math.floor(Date.now() / 1000) - Number(parts.t));
  if (Number.isNaN(age) || age > toleranceSec) return false;

  const expected = crypto
    .createHmac("sha256", secret)
    .update(`${parts.t}.`)
    .update(rawBody)
    .digest("hex");

  const a = Buffer.from(expected, "hex");
  const b = Buffer.from(parts.v1, "hex");
  return a.length === b.length && crypto.timingSafeEqual(a, b);
}

// Missed-webhook fallback: call on your thank-you page using ?invoice_id=...
async function verifyOrderOnReturn(invoiceId) {
  const res = await fetch(`${TOBIRU_URL}/v1/checkout/${encodeURIComponent(invoiceId)}`);
  if (!res.ok) return null;
  const data = await res.json();
  return data.invoice.status === "paid" || data.invoice.status === "overpaid" ? data.invoice : null;
}

if (API_KEY) {
  const created = await createInvoice({ orderId: Date.now(), usdAmount: 15.0, token: "USDC" });
  console.log("Created invoice:", created.invoice.id);
  console.log("Checkout URL:   ", created.checkout_url);
  console.log("Deposit address:", created.invoice.deposit_address);
  console.log("Solana Pay URI: ", created.invoice.solana_pay_url);
}

// Minimal webhook receiver on :4000/webhooks/tobiru
const server = http.createServer((req, res) => {
  if (req.method === "POST" && req.url === "/webhooks/tobiru") {
    const chunks = [];
    req.on("data", (c) => chunks.push(c));
    req.on("end", () => {
      const rawBody = Buffer.concat(chunks);
      const sig = req.headers["x-webhook-signature"];
      if (!verifyWebhookSignature(rawBody, sig, WEBHOOK_SECRET)) {
        res.writeHead(401);
        return res.end("Invalid signature");
      }
      const event = JSON.parse(rawBody.toString("utf8"));
      console.log(`Verified webhook [${event.type}]:`, event.data?.id || event.id);
      if (event.type === "invoice.paid") {
        // Fulfill order here using event.data.memo / event.data.metadata
      }
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ received: true }));
    });
    return;
  }
  res.writeHead(404);
  res.end("Not found");
});

server.listen(4000, () => {
  console.log("Webhook receiver listening on http://localhost:4000/webhooks/tobiru");
});
