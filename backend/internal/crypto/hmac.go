package crypto

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SignWebhookPayload returns a Stripe-compatible X-Webhook-Signature header:
// "t=<unix_ts>,v1=<hex(HMAC-SHA256(secret, "<unix_ts>.<payload>"))>"
func SignWebhookPayload(secret string, payload []byte, ts time.Time) string {
	unixStr := strconv.FormatInt(ts.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(unixStr))
	mac.Write([]byte("."))
	mac.Write(payload)
	sig := hex.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf("t=%s,v1=%s", unixStr, sig)
}

// VerifyWebhookSignature validates an X-Webhook-Signature header against the payload and tolerance.
func VerifyWebhookSignature(secret string, payload []byte, header string, tolerance time.Duration) bool {
	var tsStr, sigHex string
	for _, part := range strings.Split(header, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			tsStr = kv[1]
		case "v1":
			sigHex = kv[1]
		}
	}
	if tsStr == "" || sigHex == "" {
		return false
	}
	tsUnix, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return false
	}
	if tolerance > 0 {
		diff := time.Since(time.Unix(tsUnix, 0))
		if diff < 0 {
			diff = -diff
		}
		if diff > tolerance {
			return false
		}
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(tsStr))
	mac.Write([]byte("."))
	mac.Write(payload)
	expected := mac.Sum(nil)
	actual, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	return hmac.Equal(expected, actual)
}
