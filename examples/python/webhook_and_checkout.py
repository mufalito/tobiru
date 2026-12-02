"""
Zero-dependency Python 3 example for Tobiru:
1. Creates a $15 USD invoice via POST /v1/invoices (with Idempotency-Key)
2. Runs a local webhook receiver verifying X-Webhook-Signature (HMAC-SHA256)

Run:
  TOBIRU_API_KEY=sk_test_... TOBIRU_WEBHOOK_SECRET=whsec_... python3 examples/python/webhook_and_checkout.py
"""

import hashlib
import hmac
import http.server
import json
import os
import time
import urllib.request

TOBIRU_URL = os.environ.get("TOBIRU_URL", "http://localhost:8080")
API_KEY = os.environ.get("TOBIRU_API_KEY", "")
WEBHOOK_SECRET = os.environ.get("TOBIRU_WEBHOOK_SECRET", "")


def create_invoice(order_id: str, usd_amount: float, token: str = "USDC") -> dict:
    payload = json.dumps({
        "token": token,
        "fiat_amount_usd": usd_amount,
        "payment_mode": "hybrid",
        "memo": f"order-{order_id}",
        "redirect_url": f"https://yourstore.com/thanks?order={order_id}",
    }).encode("utf-8")

    req = urllib.request.Request(
        f"{TOBIRU_URL}/v1/invoices",
        data=payload,
        method="POST",
        headers={
            "Authorization": f"Bearer {API_KEY}",
            "Content-Type": "application/json",
            "Idempotency-Key": f"order-{order_id}",
        },
    )
    with urllib.request.urlopen(req, timeout=10) as resp:
        return json.loads(resp.read().decode("utf-8"))


def verify_webhook_signature(raw_body: bytes, header: str, secret: str, tolerance_sec: int = 300) -> bool:
    if not header or not secret:
        return False
    parts = dict(p.strip().split("=", 1) for p in header.split(",") if "=" in p)
    ts_str, sig_hex = parts.get("t"), parts.get("v1")
    if not ts_str or not sig_hex:
        return False
    try:
        if abs(time.time() - int(ts_str)) > tolerance_sec:
            return False
    except ValueError:
        return False

    expected = hmac.new(
        secret.encode("utf-8"),
        f"{ts_str}.".encode("utf-8") + raw_body,
        hashlib.sha256,
    ).hexdigest()
    return hmac.compare_digest(expected, sig_hex)


class WebhookHandler(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        if self.path != "/webhooks/tobiru":
            self.send_response(404)
            self.end_headers()
            return
        raw_body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        sig = self.headers.get("X-Webhook-Signature", "")
        if not verify_webhook_signature(raw_body, sig, WEBHOOK_SECRET):
            self.send_response(401)
            self.end_headers()
            self.wfile.write(b"Invalid signature")
            return
        event = json.loads(raw_body.decode("utf-8"))
        print(f"Verified webhook [{event['type']}]:", event.get("id"))
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b'{"received":true}')


if __name__ == "__main__":
    if API_KEY:
        created = create_invoice(str(int(time.time())), 15.0, "USDC")
        print("Created invoice:", created["invoice"]["id"])
        print("Checkout URL:   ", created["checkout_url"])

    print("Webhook receiver listening on http://localhost:4001/webhooks/tobiru")
    http.server.HTTPServer(("127.0.0.1", 4001), WebhookHandler).serve_forever()
