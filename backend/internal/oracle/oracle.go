package oracle

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/paymentgateway/solana-gateway/internal/db"
)

const (
	defaultJupiterURL   = "https://api.jup.ag/price/v3"
	defaultCoinGeckoURL = "https://api.coingecko.com/api/v3"
	wrappedSOLMint      = "So11111111111111111111111111111111111111112"
)

type cacheEntry struct {
	price     float64
	expiresAt time.Time
}

type Oracle struct {
	httpClient   *http.Client
	jupiterURL   string
	coingeckoURL string
	jupiterKey   string
	coingeckoKey string
	cacheTTL     time.Duration

	mu    sync.RWMutex
	cache map[string]cacheEntry
}

func New(jupiterAPIKey, coingeckoAPIKey string) *Oracle {
	return &Oracle{
		httpClient:   &http.Client{Timeout: 6 * time.Second},
		jupiterURL:   defaultJupiterURL,
		coingeckoURL: defaultCoinGeckoURL,
		jupiterKey:   jupiterAPIKey,
		coingeckoKey: coingeckoAPIKey,
		cacheTTL:     30 * time.Second,
		cache:        make(map[string]cacheEntry),
	}
}

// GetTokenUSDPrice returns the USD price for 1 whole token.
// Resolution order: fixed_usd_price -> cache -> Jupiter v3 -> CoinGecko (SOL or SPL by mint).
func (o *Oracle) GetTokenUSDPrice(ctx context.Context, tok *db.Token) (float64, error) {
	if tok.FixedUSDPrice != nil && *tok.FixedUSDPrice > 0 {
		return *tok.FixedUSDPrice, nil
	}

	lookupMint := tok.PriceMint
	if lookupMint == "" {
		if tok.MintAddress == db.NativeSOLMint {
			lookupMint = wrappedSOLMint
		} else {
			lookupMint = tok.MintAddress
		}
	}

	o.mu.RLock()
	if entry, ok := o.cache[lookupMint]; ok && time.Now().Before(entry.expiresAt) {
		o.mu.RUnlock()
		return entry.price, nil
	}
	o.mu.RUnlock()

	price, err := o.fetchJupiterPrice(ctx, lookupMint)
	if err != nil {
		cgPrice, cgErr := o.fetchCoinGeckoPrice(ctx, lookupMint)
		if cgErr == nil && cgPrice > 0 {
			price = cgPrice
			err = nil
		} else {
			return 0, fmt.Errorf("jupiter: %v; coingecko: %v", err, cgErr)
		}
	}

	o.mu.Lock()
	o.cache[lookupMint] = cacheEntry{price: price, expiresAt: time.Now().Add(o.cacheTTL)}
	o.mu.Unlock()

	return price, nil
}

// ConvertUSDToAtomic converts a USD amount into human-friendly atomic token units
// (rounded up to a clean number of decimals to avoid long fractional tails and under-quoting)
// and returns (atomicAmount, usdPricePerToken).
func (o *Oracle) ConvertUSDToAtomic(ctx context.Context, tok *db.Token, usdAmount float64) (int64, float64, error) {
	if usdAmount <= 0 {
		return 0, 0, fmt.Errorf("usd amount must be positive")
	}
	price, err := o.GetTokenUSDPrice(ctx, tok)
	if err != nil {
		return 0, 0, fmt.Errorf("fetch token price for %s: %w", tok.Symbol, err)
	}
	if price <= 0 {
		return 0, 0, fmt.Errorf("invalid price %f for %s", price, tok.Symbol)
	}

	raw := usdAmount / price
	displayDec := humanDisplayDecimals(raw, tok.Decimals)
	step := math.Pow10(displayDec)
	roundedUnits := int64(math.Ceil(raw*step - 1e-12))
	if roundedUnits <= 0 {
		roundedUnits = 1
	}
	multiplier := int64(math.Pow10(tok.Decimals - displayDec))
	atomic := roundedUnits * multiplier
	if atomic <= 0 {
		atomic = 1
	}
	return atomic, price, nil
}

func humanDisplayDecimals(raw float64, maxDecimals int) int {
	var dec int
	switch {
	case raw >= 1000:
		dec = 0
	case raw >= 10:
		dec = 2
	case raw >= 0.1:
		dec = 3
	case raw >= 0.001:
		dec = 4
	default:
		dec = 6
	}
	if dec > maxDecimals {
		return maxDecimals
	}
	return dec
}

func (o *Oracle) fetchJupiterPrice(ctx context.Context, mint string) (float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.jupiterURL+"?ids="+url.QueryEscape(mint), nil)
	if err != nil {
		return 0, err
	}
	if o.jupiterKey != "" {
		req.Header.Set("x-api-key", o.jupiterKey)
	}
	resp, err := o.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("jupiter price api status %d", resp.StatusCode)
	}

	var parsed map[string]struct {
		USDPrice float64 `json:"usdPrice"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return 0, err
	}
	entry, ok := parsed[mint]
	if !ok || entry.USDPrice <= 0 {
		return 0, fmt.Errorf("mint %s not returned by jupiter price api", mint)
	}
	return entry.USDPrice, nil
}

func (o *Oracle) fetchCoinGeckoPrice(ctx context.Context, mint string) (float64, error) {
	var endpoint string
	isSOL := mint == wrappedSOLMint
	if isSOL {
		endpoint = o.coingeckoURL + "/simple/price?ids=solana&vs_currencies=usd"
	} else {
		endpoint = o.coingeckoURL + "/simple/token_price/solana?contract_addresses=" + url.QueryEscape(mint) + "&vs_currencies=usd"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	if o.coingeckoKey != "" {
		req.Header.Set("x-cg-demo-api-key", o.coingeckoKey)
	}
	resp, err := o.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("coingecko status %d", resp.StatusCode)
	}

	var parsed map[string]struct {
		USD float64 `json:"usd"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return 0, err
	}

	targetKey := mint
	if isSOL {
		targetKey = "solana"
	}
	for k, v := range parsed {
		if strings.EqualFold(k, targetKey) && v.USD > 0 {
			return v.USD, nil
		}
	}
	return 0, fmt.Errorf("mint %s not returned by coingecko", mint)
}
