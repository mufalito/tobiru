package webhooks

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/paymentgateway/solana-gateway/internal/crypto"
	"github.com/paymentgateway/solana-gateway/internal/db"
)

func TestWebhookDeliveryAndSignature(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	secret := "whsec_unit_test_secret"
	var receivedBody []byte
	var receivedSig string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedSig = r.Header.Get("X-Webhook-Signature")
		receivedBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	ep := &db.WebhookEndpoint{
		ID:        "wh_1",
		URL:       srv.URL,
		Secret:    secret,
		Events:    []string{"*"},
		Enabled:   true,
		CreatedAt: time.Now().UTC(),
	}
	if err := store.CreateWebhookEndpoint(ep); err != nil {
		t.Fatal(err)
	}

	disp := NewDispatcher(store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	del, err := disp.SendTestEvent(context.Background(), ep)
	if err != nil {
		t.Fatalf("send test event: %v", err)
	}
	if del.Status != db.WebhookStatusDelivered || del.HTTPStatus != 200 {
		t.Fatalf("expected delivered 200, got %s (%d)", del.Status, del.HTTPStatus)
	}
	if !crypto.VerifyWebhookSignature(secret, receivedBody, receivedSig, 5*time.Minute) {
		t.Fatalf("signature verification failed for %q", receivedSig)
	}
}
