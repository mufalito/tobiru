// Zero-dependency Go example for Tobiru:
// Creates a $15 USD invoice and demonstrates HMAC-SHA256 webhook verification.
//
// Run:
//   TOBIRU_API_KEY=sk_test_... go run examples/go/main.go
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func verifyWebhookSignature(secret string, payload []byte, header string, tolerance time.Duration) bool {
	var tsStr, sigHex string
	for _, part := range strings.Split(header, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		if kv[0] == "t" {
			tsStr = kv[1]
		} else if kv[0] == "v1" {
			sigHex = kv[1]
		}
	}
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil || sigHex == "" {
		return false
	}
	if diff := time.Since(time.Unix(ts, 0)); diff > tolerance || diff < -tolerance {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(tsStr + "."))
	mac.Write(payload)
	actual, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	return hmac.Equal(mac.Sum(nil), actual)
}

func main() {
	baseURL := os.Getenv("TOBIRU_URL")
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	apiKey := os.Getenv("TOBIRU_API_KEY")
	if apiKey == "" {
		log.Fatal("set TOBIRU_API_KEY=sk_test_...")
	}

	body, _ := json.Marshal(map[string]any{
		"token":           "SOL",
		"fiat_amount_usd": 15.0,
		"payment_mode":    "hybrid",
		"memo":            "order-go-1",
	})
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/v1/invoices", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", fmt.Sprintf("go-demo-%d", time.Now().Unix()))

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	fmt.Printf("HTTP %d:\n%s\n", resp.StatusCode, string(raw))

	// Example webhook handler using verifyWebhookSignature:
	secret := os.Getenv("TOBIRU_WEBHOOK_SECRET")
	http.HandleFunc("/webhooks/tobiru", func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		if !verifyWebhookSignature(secret, payload, r.Header.Get("X-Webhook-Signature"), 5*time.Minute) {
			http.Error(w, "invalid signature", http.StatusUnauthorized)
			return
		}
		fmt.Printf("Verified webhook [%s]\n", r.Header.Get("X-Webhook-Event"))
		w.WriteHeader(http.StatusOK)
	})
}
