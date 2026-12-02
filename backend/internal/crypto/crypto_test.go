package crypto

import (
	"bytes"
	"crypto/rand"
	"testing"
	"time"
)

func TestAESGCMRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	secret := []byte("solana-private-key-bytes-64-length-simulation")

	enc, err := EncryptAESGCM(key, secret)
	if err != nil {
		t.Fatalf("encrypt failed: %v", err)
	}
	dec, err := DecryptAESGCM(key, enc)
	if err != nil {
		t.Fatalf("decrypt failed: %v", err)
	}
	if !bytes.Equal(dec, secret) {
		t.Fatalf("expected %q, got %q", secret, dec)
	}

	// Wrong key must fail
	wrongKey := make([]byte, 32)
	if _, err := DecryptAESGCM(wrongKey, enc); err == nil {
		t.Fatal("expected decryption with wrong key to fail")
	}
}

func TestWebhookHMACSignAndVerify(t *testing.T) {
	secret := "whsec_test_secret_123"
	payload := []byte(`{"id":"evt_1","type":"invoice.paid"}`)
	now := time.Now()

	header := SignWebhookPayload(secret, payload, now)
	if !VerifyWebhookSignature(secret, payload, header, 5*time.Minute) {
		t.Fatalf("expected valid signature for header %q", header)
	}
	if VerifyWebhookSignature(secret, []byte(`{"tampered":true}`), header, 5*time.Minute) {
		t.Fatal("expected tampered payload to fail verification")
	}
	if VerifyWebhookSignature("wrong_secret", payload, header, 5*time.Minute) {
		t.Fatal("expected wrong secret to fail verification")
	}

	oldHeader := SignWebhookPayload(secret, payload, now.Add(-10*time.Minute))
	if VerifyWebhookSignature(secret, payload, oldHeader, 5*time.Minute) {
		t.Fatal("expected expired timestamp to fail verification")
	}
}

func TestGenerateAPIKey(t *testing.T) {
	raw, prefix, hash, err := GenerateAPIKey("devnet")
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 20 || prefix != raw[:14] {
		t.Fatalf("unexpected key/prefix: %q / %q", raw, prefix)
	}
	if HashAPIKey(raw) != hash {
		t.Fatal("hash mismatch")
	}
}
