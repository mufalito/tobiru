package api

import (
	"net/http"
)

const swaggerHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>API Docs — Tobiru</title>
  <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css" />
  <style>
    body { margin: 0; background: #0b0e14; }
    .topbar { display: none; }
  </style>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.onload = () => {
      SwaggerUIBundle({
        url: "/openapi.json",
        dom_id: "#swagger-ui",
        persistAuthorization: true,
        tryItOutEnabled: true
      });
    };
  </script>
</body>
</html>`

func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(swaggerHTML))
}

func (s *Server) handleOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	spec := map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       "Tobiru API",
			"version":     "1.0.0",
			"description": "Self-hosted Solana payment gateway for SOL, USDC, and SPL tokens. Click **Authorize** and paste your `sk_test_...` / `sk_live_...` API key to try endpoints live.",
		},
		"servers": []map[string]any{
			{"url": s.cfg.PublicBaseURL, "description": "Current Gateway (" + s.cfg.Network + ")"},
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "API Key",
				},
			},
		},
		"paths": map[string]any{
			"/health": map[string]any{
				"get": map[string]any{
					"tags":      []string{"System"},
					"summary":   "Health check",
					"responses": map[string]any{"200": map[string]any{"description": "Gateway health and network info"}},
				},
			},
			"/v1/stats": map[string]any{
				"get": map[string]any{
					"tags":      []string{"System"},
					"summary":   "Dashboard KPIs & volume by token",
					"security":  []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{"200": map[string]any{"description": "Stats summary"}},
				},
			},
			"/v1/tokens": map[string]any{
				"get": map[string]any{
					"tags":    []string{"Tokens"},
					"summary": "List configured SOL/SPL tokens",
					"parameters": []map[string]any{
						{"name": "enabled", "in": "query", "schema": map[string]any{"type": "boolean"}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "Token list"}},
				},
				"post": map[string]any{
					"tags":     []string{"Tokens"},
					"summary":  "Add an SPL token",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"requestBody": jsonBody(map[string]any{
						"symbol":          "BONK",
						"name":            "Bonk",
						"mint_address":    "DezXAZ8z7PnrnRJjz3wXBoRgixCa6xjnB7YaB1pPB263",
						"decimals":        5,
						"price_mint":      "DezXAZ8z7PnrnRJjz3wXBoRgixCa6xjnB7YaB1pPB263",
						"fixed_usd_price": nil,
					}),
					"responses": map[string]any{"201": map[string]any{"description": "Created token"}},
				},
			},
			"/v1/tokens/{id}": map[string]any{
				"patch": map[string]any{
					"tags":       []string{"Tokens"},
					"summary":    "Enable/disable or update token pricing",
					"security":   []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{pathParam("id", "Token ID or symbol")},
					"requestBody": jsonBody(map[string]any{
						"enabled": true,
					}),
					"responses": map[string]any{"200": map[string]any{"description": "Updated token"}},
				},
				"delete": map[string]any{
					"tags":       []string{"Tokens"},
					"summary":    "Delete an unused token",
					"security":   []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{pathParam("id", "Token ID")},
					"responses":  map[string]any{"200": map[string]any{"description": "Deleted"}},
				},
			},
			"/v1/quote": map[string]any{
				"get": map[string]any{
					"tags":    []string{"Tokens"},
					"summary": "Preview live USD-to-token quote",
					"parameters": []map[string]any{
						{"name": "token", "in": "query", "required": true, "schema": map[string]any{"type": "string", "example": "SOL"}},
						{"name": "usd", "in": "query", "required": true, "schema": map[string]any{"type": "number", "example": 10}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "Quote result"}},
				},
			},
			"/v1/invoices": map[string]any{
				"get": map[string]any{
					"tags":     []string{"Invoices"},
					"summary":  "List invoices",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{
						{"name": "status", "in": "query", "schema": map[string]any{"type": "string"}},
						{"name": "limit", "in": "query", "schema": map[string]any{"type": "integer", "default": 50}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "Invoice list"}},
				},
				"post": map[string]any{
					"tags":     []string{"Invoices"},
					"summary":  "Create an invoice (token amount or live USD quote)",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{
						{"name": "Idempotency-Key", "in": "header", "required": false, "schema": map[string]any{"type": "string"}},
					},
					"requestBody": jsonBody(map[string]any{
						"token":           "SOL",
						"fiat_amount_usd": 5.0,
						"payment_mode":    "hybrid",
						"memo":            "order-1001",
					}),
					"responses": map[string]any{"201": map[string]any{"description": "Created invoice + checkout_url"}},
				},
			},
			"/v1/invoices/export.csv": map[string]any{
				"get": map[string]any{
					"tags":      []string{"Invoices"},
					"summary":   "Export invoices & tx hashes to CSV for accounting",
					"security":  []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{"200": map[string]any{"description": "CSV file download"}},
				},
			},
			"/v1/invoices/{id}": map[string]any{
				"get": map[string]any{
					"tags":       []string{"Invoices"},
					"summary":    "Get invoice by ID",
					"security":   []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{pathParam("id", "Invoice ID")},
					"responses":  map[string]any{"200": map[string]any{"description": "Invoice details"}},
				},
			},
			"/v1/invoices/{id}/cancel": map[string]any{
				"post": map[string]any{
					"tags":       []string{"Invoices"},
					"summary":    "Cancel a pending invoice",
					"security":   []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{pathParam("id", "Invoice ID")},
					"responses":  map[string]any{"200": map[string]any{"description": "Cancelled invoice"}},
				},
			},
			"/v1/checkout/{id}": map[string]any{
				"get": map[string]any{
					"tags":       []string{"Checkout (Public)"},
					"summary":    "Get public checkout payload",
					"parameters": []map[string]any{pathParam("id", "Invoice ID")},
					"responses":  map[string]any{"200": map[string]any{"description": "Public checkout state"}},
				},
			},
			"/v1/checkout/{id}/verify": map[string]any{
				"post": map[string]any{
					"tags":        []string{"Checkout (Public)"},
					"summary":     "Verify a Solana transaction signature immediately",
					"parameters":  []map[string]any{pathParam("id", "Invoice ID")},
					"requestBody": jsonBody(map[string]any{"signature": "3hhnXx..."}),
					"responses":   map[string]any{"200": map[string]any{"description": "Verification result"}},
				},
			},
			"/v1/checkout/{id}/token": map[string]any{
				"post": map[string]any{
					"tags":        []string{"Checkout (Public)"},
					"summary":     "Switch payment token on an unpaid USD invoice",
					"parameters":  []map[string]any{pathParam("id", "Invoice ID")},
					"requestBody": jsonBody(map[string]any{"token": "SOL"}),
					"responses":   map[string]any{"200": map[string]any{"description": "Updated checkout payload"}},
				},
			},
			"/v1/sweeps": map[string]any{
				"get": map[string]any{
					"tags":      []string{"Sweeper"},
					"summary":   "List deposit address auto-sweep jobs",
					"security":  []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{"200": map[string]any{"description": "Sweep jobs"}},
				},
			},
			"/v1/sweeps/{id}/retry": map[string]any{
				"post": map[string]any{
					"tags":       []string{"Sweeper"},
					"summary":    "Re-queue a failed or paused sweep job",
					"security":   []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{pathParam("id", "Sweep job ID")},
					"responses":  map[string]any{"200": map[string]any{"description": "Sweep job queued"}},
				},
			},
			"/v1/payment_links": map[string]any{
				"get": map[string]any{
					"tags":      []string{"Payment Links"},
					"summary":   "List payment links",
					"security":  []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{"200": map[string]any{"description": "Payment links"}},
				},
				"post": map[string]any{
					"tags":     []string{"Payment Links"},
					"summary":  "Create a reusable payment link",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"requestBody": jsonBody(map[string]any{
						"title":           "Pro Plan",
						"description":     "Monthly membership",
						"amount_mode":     "fixed_usd",
						"fiat_amount_usd": 29.0,
						"payment_mode":    "hybrid",
					}),
					"responses": map[string]any{"201": map[string]any{"description": "Created payment link"}},
				},
			},
			"/v1/pay/{slug}": map[string]any{
				"get": map[string]any{
					"tags":       []string{"Checkout (Public)"},
					"summary":    "Get public payment link info",
					"parameters": []map[string]any{pathParam("slug", "Payment link slug")},
					"responses":  map[string]any{"200": map[string]any{"description": "Link details + allowed tokens"}},
				},
				"post": map[string]any{
					"tags":        []string{"Checkout (Public)"},
					"summary":     "Instantiate a fresh invoice from a payment link",
					"parameters":  []map[string]any{pathParam("slug", "Payment link slug")},
					"requestBody": jsonBody(map[string]any{"token": "USDC"}),
					"responses":   map[string]any{"201": map[string]any{"description": "Created invoice"}},
				},
			},
			"/v1/webhooks": map[string]any{
				"get": map[string]any{
					"tags":      []string{"Webhooks"},
					"summary":   "List webhook endpoints",
					"security":  []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{"200": map[string]any{"description": "Webhook endpoints"}},
				},
				"post": map[string]any{
					"tags":     []string{"Webhooks"},
					"summary":  "Create a webhook endpoint",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"requestBody": jsonBody(map[string]any{
						"url":         "https://example.com/webhooks/solana",
						"description": "Order fulfillment",
						"events":      []string{"*"},
					}),
					"responses": map[string]any{"201": map[string]any{"description": "Created endpoint with signing secret"}},
				},
			},
			"/v1/webhooks/{id}/test": map[string]any{
				"post": map[string]any{
					"tags":       []string{"Webhooks"},
					"summary":    "Send a signed webhook.test event",
					"security":   []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{pathParam("id", "Webhook endpoint ID")},
					"responses":  map[string]any{"200": map[string]any{"description": "Delivery result"}},
				},
			},
			"/v1/webhooks/{id}/deliveries": map[string]any{
				"get": map[string]any{
					"tags":       []string{"Webhooks"},
					"summary":    "List delivery logs for an endpoint",
					"security":   []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{pathParam("id", "Webhook endpoint ID")},
					"responses":  map[string]any{"200": map[string]any{"description": "Delivery logs"}},
				},
			},
			"/v1/api_keys": map[string]any{
				"get": map[string]any{
					"tags":      []string{"API Keys"},
					"summary":   "List API keys",
					"security":  []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{"200": map[string]any{"description": "API keys"}},
				},
				"post": map[string]any{
					"tags":        []string{"API Keys"},
					"summary":     "Generate a new API key",
					"security":    []map[string]any{{"bearerAuth": []string{}}},
					"requestBody": jsonBody(map[string]any{"name": "Backend Service"}),
					"responses":   map[string]any{"201": map[string]any{"description": "Created key + one-time secret"}},
				},
			},
			"/v1/settings": map[string]any{
				"get": map[string]any{
					"tags":      []string{"Settings"},
					"summary":   "Get custom checkout branding settings",
					"responses": map[string]any{"200": map[string]any{"description": "Branding settings"}},
				},
				"patch": map[string]any{
					"tags":     []string{"Settings"},
					"summary":  "Update custom checkout branding (store name, logo, accent color)",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"requestBody": jsonBody(map[string]any{
						"store_name":    "Acme Store",
						"logo_url":      "https://example.com/logo.png",
						"brand_color":   "#2563eb",
						"support_email": "support@example.com",
					}),
					"responses": map[string]any{"200": map[string]any{"description": "Updated branding"}},
				},
			},
		},
	}
	writeJSON(w, http.StatusOK, spec)
}

func pathParam(name, desc string) map[string]any {
	return map[string]any{
		"name":        name,
		"in":          "path",
		"required":    true,
		"description": desc,
		"schema":      map[string]any{"type": "string"},
	}
}

func jsonBody(example map[string]any) map[string]any {
	return map[string]any{
		"required": true,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema":  map[string]any{"type": "object"},
				"example": example,
			},
		},
	}
}
