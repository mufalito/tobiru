package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	sol "github.com/gagliardetto/solana-go"
	"github.com/google/uuid"
	"github.com/paymentgateway/solana-gateway/internal/db"
	"github.com/paymentgateway/solana-gateway/internal/solana"
)

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request) {
	onlyEnabled := r.URL.Query().Get("enabled") == "true"
	tokens, err := s.store.ListTokens(onlyEnabled)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if tokens == nil {
		tokens = []db.Token{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": tokens})
}

type createTokenReq struct {
	Symbol        string   `json:"symbol"`
	Name          string   `json:"name"`
	MintAddress   string   `json:"mint_address"`
	Decimals      *int     `json:"decimals"`
	TokenProgram  string   `json:"token_program"`
	PriceMint     string   `json:"price_mint"`
	FixedUSDPrice *float64 `json:"fixed_usd_price"`
	LogoURL       string   `json:"logo_url"`
	Enabled       *bool    `json:"enabled"`
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	var req createTokenReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Symbol = strings.ToUpper(strings.TrimSpace(req.Symbol))
	req.Name = strings.TrimSpace(req.Name)
	req.MintAddress = strings.TrimSpace(req.MintAddress)
	if req.Symbol == "" || req.MintAddress == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "symbol and mint_address are required")
		return
	}
	if req.Name == "" {
		req.Name = req.Symbol
	}

	var decimals int
	tokenProgram := strings.ToLower(strings.TrimSpace(req.TokenProgram))
	if req.MintAddress == db.NativeSOLMint {
		decimals = 9
		tokenProgram = db.TokenProgramSPL
	} else {
		if _, err := sol.PublicKeyFromBase58(req.MintAddress); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_mint", "mint_address must be a valid base58 Solana public key or 'SOL'")
			return
		}
		if req.Decimals != nil {
			decimals = *req.Decimals
			if tokenProgram == "" {
				tokenProgram = db.TokenProgramSPL
			}
		} else {
			d, detectedProg, err := s.solana.GetMintInfo(r.Context(), req.MintAddress)
			if err != nil {
				writeError(w, http.StatusBadRequest, "mint_lookup_failed", "could not auto-fetch decimals from RPC (provide decimals explicitly): "+err.Error())
				return
			}
			decimals = d
			if tokenProgram == "" {
				tokenProgram = detectedProg
			}
		}
	}
	if tokenProgram != db.TokenProgramSPL && tokenProgram != db.TokenProgramToken22 {
		writeError(w, http.StatusBadRequest, "invalid_token_program", "token_program must be 'spl' or 'token_2022'")
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	tok := &db.Token{
		ID:            "tok_" + strings.ToLower(req.Symbol) + "_" + uuid.NewString()[:6],
		Symbol:        req.Symbol,
		Name:          req.Name,
		MintAddress:   req.MintAddress,
		Decimals:      decimals,
		Network:       s.cfg.Network,
		TokenProgram:  tokenProgram,
		Enabled:       enabled,
		PriceMint:     strings.TrimSpace(req.PriceMint),
		FixedUSDPrice: req.FixedUSDPrice,
		LogoURL:       strings.TrimSpace(req.LogoURL),
		CreatedAt:     time.Now().UTC(),
	}
	if err := s.store.CreateToken(tok); err != nil {
		writeError(w, http.StatusConflict, "token_exists", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, tok)
}

type updateTokenReq struct {
	Enabled       *bool    `json:"enabled"`
	PriceMint     *string  `json:"price_mint"`
	FixedUSDPrice *float64 `json:"fixed_usd_price"`
	ClearFixedUSD bool     `json:"clear_fixed_usd"`
}

func (s *Server) handleUpdateToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req updateTokenReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	tok, err := s.store.UpdateToken(id, req.Enabled, req.PriceMint, req.FixedUSDPrice, req.ClearFixedUSD)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "token not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tok)
}

func (s *Server) handleDeleteToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteToken(id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "token not found")
			return
		}
		writeError(w, http.StatusConflict, "cannot_delete", "token is referenced by existing invoices: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (s *Server) handleQuote(w http.ResponseWriter, r *http.Request) {
	tokenParam := strings.TrimSpace(r.URL.Query().Get("token"))
	usdStr := strings.TrimSpace(r.URL.Query().Get("usd"))
	if tokenParam == "" || usdStr == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "query params 'token' and 'usd' are required")
		return
	}
	usdAmt, err := strconv.ParseFloat(usdStr, 64)
	if err != nil || usdAmt <= 0 {
		writeError(w, http.StatusBadRequest, "validation_error", "usd must be a positive number")
		return
	}
	tok, err := s.store.GetToken(tokenParam)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "token not found")
		return
	}
	atomic, price, err := s.oracle.ConvertUSDToAtomic(r.Context(), tok, usdAmt)
	if err != nil {
		writeError(w, http.StatusBadGateway, "oracle_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token_id":          tok.ID,
		"symbol":            tok.Symbol,
		"decimals":          tok.Decimals,
		"fiat_amount_usd":   usdAmt,
		"exchange_rate_usd": price,
		"amount_atomic":     atomic,
		"amount_display":    solana.FormatAtomic(atomic, tok.Decimals),
	})
}
