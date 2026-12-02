package solana

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	sol "github.com/gagliardetto/solana-go"
)

const (
	mainnetUSDCMint = "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"
	wrappedSOLMint  = "So11111111111111111111111111111111111111112"
	jupiterSwapBase = "https://api.jup.ag/swap/v1"
)

type JupiterSwapper struct {
	httpClient *http.Client
	baseURL    string
	apiKey     string
}

func NewJupiterSwapper(apiKey string) *JupiterSwapper {
	return &JupiterSwapper{
		httpClient: &http.Client{Timeout: 15 * time.Second},
		baseURL:    jupiterSwapBase,
		apiKey:     apiKey,
	}
}

// BuildSwapToUSDC fetches a Jupiter quote and builds a serialized swap transaction
// that routes `inputMint` (`amountAtomic`) from `userPubkey` into `destinationUSDCATA`.
func (j *JupiterSwapper) BuildSwapToUSDC(
	ctx context.Context,
	inputMint string,
	amountAtomic uint64,
	slippageBP int,
	userPubkey sol.PublicKey,
	destinationUSDCATA sol.PublicKey,
) (*sol.Transaction, error) {
	if inputMint == "SOL" {
		inputMint = wrappedSOLMint
	}
	if inputMint == mainnetUSDCMint {
		return nil, fmt.Errorf("input mint is already USDC")
	}

	// 1. Fetch quote
	qURL := fmt.Sprintf("%s/quote?inputMint=%s&outputMint=%s&amount=%s&slippageBps=%d",
		j.baseURL,
		url.QueryEscape(inputMint),
		url.QueryEscape(mainnetUSDCMint),
		strconv.FormatUint(amountAtomic, 10),
		slippageBP,
	)
	qReq, err := http.NewRequestWithContext(ctx, http.MethodGet, qURL, nil)
	if err != nil {
		return nil, err
	}
	if j.apiKey != "" {
		qReq.Header.Set("x-api-key", j.apiKey)
	}
	qResp, err := j.httpClient.Do(qReq)
	if err != nil {
		return nil, fmt.Errorf("jupiter quote request: %w", err)
	}
	defer qResp.Body.Close()
	qBody, _ := io.ReadAll(io.LimitReader(qResp.Body, 1<<20))
	if qResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jupiter quote status %d: %s", qResp.StatusCode, string(qBody))
	}

	// 2. Request swap transaction
	swapPayload := map[string]any{
		"quoteResponse":             json.RawMessage(qBody),
		"userPublicKey":             userPubkey.String(),
		"destinationTokenAccount":   destinationUSDCATA.String(),
		"wrapAndUnwrapSol":          true,
		"dynamicComputeUnitLimit":   true,
		"prioritizationFeeLamports": "auto",
	}
	bodyBytes, _ := json.Marshal(swapPayload)
	sReq, err := http.NewRequestWithContext(ctx, http.MethodPost, j.baseURL+"/swap", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	sReq.Header.Set("Content-Type", "application/json")
	if j.apiKey != "" {
		sReq.Header.Set("x-api-key", j.apiKey)
	}
	sResp, err := j.httpClient.Do(sReq)
	if err != nil {
		return nil, fmt.Errorf("jupiter swap request: %w", err)
	}
	defer sResp.Body.Close()
	sBody, _ := io.ReadAll(io.LimitReader(sResp.Body, 2<<20))
	if sResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jupiter swap status %d: %s", sResp.StatusCode, string(sBody))
	}

	var parsed struct {
		SwapTransaction string `json:"swapTransaction"`
	}
	if err := json.Unmarshal(sBody, &parsed); err != nil || parsed.SwapTransaction == "" {
		return nil, fmt.Errorf("invalid jupiter swap response")
	}

	tx, err := sol.TransactionFromBase64(parsed.SwapTransaction)
	if err != nil {
		return nil, fmt.Errorf("decode jupiter swap tx: %w", err)
	}
	return tx, nil
}
