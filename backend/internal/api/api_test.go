package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/paymentgateway/solana-gateway/internal/config"
	"github.com/paymentgateway/solana-gateway/internal/crypto"
	"github.com/paymentgateway/solana-gateway/internal/db"
	"github.com/paymentgateway/solana-gateway/internal/oracle"
	"github.com/paymentgateway/solana-gateway/internal/solana"
	"github.com/paymentgateway/solana-gateway/internal/sse"
	"github.com/paymentgateway/solana-gateway/internal/webhooks"
)

func setupTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.SeedDefaultTokens("devnet"); err != nil {
		t.Fatal(err)
	}

	rawKey, prefix, hash, err := crypto.GenerateAPIKey("devnet")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CreateAPIKey(&db.APIKey{
		ID: "key_test", Name: "Test", Prefix: prefix, KeyHash: hash, Role: "admin", Active: true, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	treasury := solana.GenerateKeypair().PublicKey().String()
	cfg := &config.Config{
		Network:           "devnet",
		SolanaRPCURL:      "https://api.devnet.solana.com",
		PublicBaseURL:     "http://localhost:8080",
		TreasuryAddress:   treasury,
		MasterKey:         bytes.Repeat([]byte{0x42}, 32),
		SolanaCommitment:  "confirmed",
		DefaultInvoiceTTL: 30 * time.Minute,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := NewServer(
		cfg,
		store,
		solana.NewClient(cfg.SolanaRPCURL, cfg.SolanaCommitment),
		oracle.New("", ""),
		webhooks.NewDispatcher(store, logger),
		sse.NewBroker(),
		logger,
	)
	return srv, rawKey
}

func TestInvoiceCreationIdempotencyAndCheckout(t *testing.T) {
	srv, apiKey := setupTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Unauthorized call should fail
	resp, err := http.Get(ts.URL + "/v1/invoices")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// 2. Create hybrid USDC invoice with Idempotency-Key
	body := `{"token":"USDC","fiat_amount_usd":25.0,"payment_mode":"hybrid","memo":"order-42"}`
	makeReq := func() *http.Response {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/invoices", bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "idem-inv-42")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	r1 := makeReq()
	defer r1.Body.Close()
	if r1.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(r1.Body)
		t.Fatalf("expected 201, got %d: %s", r1.StatusCode, string(b))
	}
	var out1 map[string]any
	_ = json.NewDecoder(r1.Body).Decode(&out1)
	inv1 := out1["invoice"].(map[string]any)
	invID := inv1["id"].(string)
	if inv1["reference_pubkey"] == nil || inv1["deposit_address"] == nil {
		t.Fatalf("expected both reference_pubkey and deposit_address in hybrid mode: %+v", inv1)
	}

	// 3. Replay with same Idempotency-Key returns same invoice ID
	r2 := makeReq()
	defer r2.Body.Close()
	if r2.Header.Get("X-Idempotency-Replayed") != "true" {
		t.Fatal("expected X-Idempotency-Replayed header")
	}
	var out2 map[string]any
	_ = json.NewDecoder(r2.Body).Decode(&out2)
	if out2["invoice"].(map[string]any)["id"].(string) != invID {
		t.Fatal("idempotency replay returned different invoice id")
	}

	// 4. Public checkout endpoint works without API key
	pubResp, err := http.Get(ts.URL + "/v1/checkout/" + invID)
	if err != nil {
		t.Fatal(err)
	}
	defer pubResp.Body.Close()
	if pubResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on public checkout, got %d", pubResp.StatusCode)
	}
}

func TestPaymentLinkFlow(t *testing.T) {
	srv, apiKey := setupTestServer(t)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	linkBody := `{"title":"Pro Plan","amount_mode":"fixed_usd","fiat_amount_usd":15.0,"payment_mode":"hybrid"}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/payment_links", bytes.NewBufferString(linkBody))
	req.Header.Set("X-API-Key", apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}
	var created map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&created)
	slug := created["payment_link"].(map[string]any)["slug"].(string)

	// Instantiate an invoice from the public payment link in USDC
	instResp, err := http.Post(ts.URL+"/v1/pay/"+slug, "application/json", bytes.NewBufferString(`{"token":"USDC"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer instResp.Body.Close()
	if instResp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(instResp.Body)
		t.Fatalf("expected 201 instantiating payment link, got %d: %s", instResp.StatusCode, string(b))
	}

	// Test CSV Export & Sweeps endpoints
	csvReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/invoices/export.csv", nil)
	csvReq.Header.Set("Authorization", "Bearer "+apiKey)
	csvResp, err := http.DefaultClient.Do(csvReq)
	if err != nil {
		t.Fatal(err)
	}
	defer csvResp.Body.Close()
	if csvResp.StatusCode != http.StatusOK || csvResp.Header.Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatalf("unexpected csv response: %d %s", csvResp.StatusCode, csvResp.Header.Get("Content-Type"))
	}

	swpReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/sweeps", nil)
	swpReq.Header.Set("Authorization", "Bearer "+apiKey)
	swpResp, err := http.DefaultClient.Do(swpReq)
	if err != nil {
		t.Fatal(err)
	}
	defer swpResp.Body.Close()
	if swpResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /v1/sweeps, got %d", swpResp.StatusCode)
	}
}
