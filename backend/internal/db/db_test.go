package db

import (
	"testing"
	"time"
)

func TestStoreMigrationsAndCRUD(t *testing.T) {
	store, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	if err := store.SeedDefaultTokens("devnet"); err != nil {
		t.Fatalf("seed tokens: %v", err)
	}

	tokens, err := store.ListTokens(true)
	if err != nil {
		t.Fatalf("list tokens: %v", err)
	}
	if len(tokens) != 2 {
		t.Fatalf("expected 2 seeded tokens (SOL, USDC), got %d", len(tokens))
	}

	ref := "RefPubkey1111111111111111111111111111111111"
	dep := "DepPubkey1111111111111111111111111111111111"
	now := time.Now().UTC()
	inv := &Invoice{
		ID:               "inv_test_1",
		Status:           InvoiceStatusPending,
		PaymentMode:      PaymentModeHybrid,
		TokenID:          "tok_usdc",
		AmountExpected:   25_000_000,
		RecipientAddress: "Treasury11111111111111111111111111111111111",
		ReferencePubkey:  &ref,
		DepositAddress:   &dep,
		SolanaPayURL:     "solana:Treasury?amount=25",
		Metadata:         map[string]any{"order_id": "ord_99"},
		ExpiresAt:        now.Add(30 * time.Minute),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := store.CreateInvoice(inv); err != nil {
		t.Fatalf("create invoice: %v", err)
	}

	got, err := store.GetInvoice("inv_test_1")
	if err != nil {
		t.Fatalf("get invoice: %v", err)
	}
	if got.AmountExpected != 25_000_000 || got.Token == nil || got.Token.Symbol != "USDC" {
		t.Fatalf("unexpected invoice: %+v", got)
	}

	// Idempotency key round-trip
	rec := &IdempotencyRecord{
		Key:            "idem-123",
		Method:         "POST",
		Path:           "/v1/invoices",
		RequestHash:    "abc",
		ResponseStatus: 201,
		ResponseBody:   `{"id":"inv_test_1"}`,
		CreatedAt:      now,
		ExpiresAt:      now.Add(24 * time.Hour),
	}
	if err := store.SaveIdempotencyRecord(rec); err != nil {
		t.Fatalf("save idempotency: %v", err)
	}
	gotRec, err := store.GetIdempotencyRecord("idem-123")
	if err != nil || gotRec.ResponseStatus != 201 {
		t.Fatalf("get idempotency failed: %v, %+v", err, gotRec)
	}
}
