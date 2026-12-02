package solana

import (
	"fmt"
	"math/big"
	"net/url"
	"strings"

	"github.com/paymentgateway/solana-gateway/internal/db"
)

// FormatAtomic converts an atomic integer amount and token decimals into a clean decimal string
// without trailing zeroes (e.g., 25_000_000 with 6 decimals -> "25", 1_500_000 -> "1.5").
func FormatAtomic(amount int64, decimals int) string {
	if decimals <= 0 {
		return fmt.Sprintf("%d", amount)
	}
	neg := amount < 0
	if neg {
		amount = -amount
	}
	div := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	r := new(big.Rat).SetFrac(big.NewInt(amount), div)
	s := r.FloatString(decimals)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	if neg {
		return "-" + s
	}
	return s
}

// ParseDecimalToAtomic converts a human-readable decimal string (e.g., "25.5") into atomic base units.
func ParseDecimalToAtomic(decimalStr string, decimals int) (int64, error) {
	decimalStr = strings.TrimSpace(decimalStr)
	if decimalStr == "" {
		return 0, fmt.Errorf("empty amount")
	}
	r, ok := new(big.Rat).SetString(decimalStr)
	if !ok {
		return 0, fmt.Errorf("invalid decimal amount %q", decimalStr)
	}
	if r.Sign() <= 0 {
		return 0, fmt.Errorf("amount must be positive")
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	scaled := new(big.Rat).Mul(r, new(big.Rat).SetInt(scale))
	if !scaled.IsInt() {
		return 0, fmt.Errorf("amount %q exceeds token precision (%d decimals)", decimalStr, decimals)
	}
	val := scaled.Num()
	if !val.IsInt64() {
		return 0, fmt.Errorf("amount %q overflows int64", decimalStr)
	}
	return val.Int64(), nil
}

// BuildSolanaPayURL creates a spec-compliant Solana Pay transfer request URI.
// See https://docs.solanapay.com/spec
func BuildSolanaPayURL(recipient string, amountAtomic int64, tok *db.Token, referencePubkey, label, message, memo string) string {
	q := url.Values{}
	q.Set("amount", FormatAtomic(amountAtomic, tok.Decimals))
	if tok.MintAddress != db.NativeSOLMint {
		q.Set("spl-token", tok.MintAddress)
	}
	if referencePubkey != "" {
		q.Set("reference", referencePubkey)
	}
	if label != "" {
		q.Set("label", label)
	}
	if message != "" {
		q.Set("message", message)
	}
	if memo != "" {
		q.Set("memo", memo)
	}
	return fmt.Sprintf("solana:%s?%s", recipient, q.Encode())
}
