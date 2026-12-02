package oracle

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/paymentgateway/solana-gateway/internal/db"
)

func TestOracleJupiterAndFixedPrice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"So11111111111111111111111111111111111111112":{"usdPrice":200.0}}`))
	}))
	defer srv.Close()

	o := New("", "")
	o.jupiterURL = srv.URL

	solTok := &db.Token{
		Symbol:      "SOL",
		MintAddress: db.NativeSOLMint,
		Decimals:    9,
		PriceMint:   wrappedSOLMint,
	}
	atomic, price, err := o.ConvertUSDToAtomic(context.Background(), solTok, 50.0)
	if err != nil {
		t.Fatalf("convert failed: %v", err)
	}
	if price != 200.0 {
		t.Fatalf("expected price 200.0, got %f", price)
	}
	if atomic != 250_000_000 {
		t.Fatalf("expected 250000000 lamports (0.25 SOL), got %d", atomic)
	}

	one := 1.0
	usdc := &db.Token{
		Symbol:        "USDC",
		MintAddress:   "4zMMC9srt5Ri5X14GAgXhaHii3GnPAEERYPJgZJDncDU",
		Decimals:      6,
		FixedUSDPrice: &one,
	}
	uAtomic, uPrice, err := o.ConvertUSDToAtomic(context.Background(), usdc, 19.99)
	if err != nil {
		t.Fatalf("usdc convert failed: %v", err)
	}
	if uPrice != 1.0 || uAtomic != 19_990_000 {
		t.Fatalf("expected 19990000 at $1.0, got %d at %f", uAtomic, uPrice)
	}

	// Verify human-friendly rounding: $1 / $200 = 0.005 SOL -> 5_000_000 lamports
	// and $1.37 / $200 = 0.00685 SOL -> rounds up cleanly to 0.0069 SOL (6_900_000 lamports)
	smallAtomic, _, err := o.ConvertUSDToAtomic(context.Background(), solTok, 1.37)
	if err != nil {
		t.Fatalf("small sol convert failed: %v", err)
	}
	if smallAtomic != 6_900_000 {
		t.Fatalf("expected clean 6900000 lamports (0.0069 SOL), got %d", smallAtomic)
	}
}

func TestOracleCoinGeckoSPLFallback(t *testing.T) {
	jupFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer jupFail.Close()

	const bonkMint = "DezXAZ8z7PnrnRJjz3wXBoRgixCa6xjnB7YaB1pPB263"
	cgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"DezXAZ8z7PnrnRJjz3wXBoRgixCa6xjnB7YaB1pPB263":{"usd":0.000025}}`))
	}))
	defer cgSrv.Close()

	o := New("", "cg-demo-key")
	o.jupiterURL = jupFail.URL
	o.coingeckoURL = cgSrv.URL

	bonk := &db.Token{Symbol: "BONK", MintAddress: bonkMint, Decimals: 5}
	atomic, price, err := o.ConvertUSDToAtomic(context.Background(), bonk, 1.0)
	if err != nil {
		t.Fatalf("coingecko fallback failed: %v", err)
	}
	if price != 0.000025 {
		t.Fatalf("expected 0.000025, got %f", price)
	}
	// $1 / 0.000025 = 40,000 BONK -> 40,000 * 10^5 = 4_000_000_000 atomic
	if atomic != 4_000_000_000 {
		t.Fatalf("expected 4000000000 atomic BONK, got %d", atomic)
	}
}
