package api

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/paymentgateway/solana-gateway/internal/crypto"
	"github.com/paymentgateway/solana-gateway/internal/db"
	"github.com/paymentgateway/solana-gateway/internal/solana"
)

type createInvoiceReq struct {
	Token           string         `json:"token"`
	Amount          string         `json:"amount"`
	AmountAtomic    int64          `json:"amount_atomic"`
	FiatAmountUSD   *float64       `json:"fiat_amount_usd"`
	PaymentMode     string         `json:"payment_mode"`
	Memo            string         `json:"memo"`
	CustomerEmail   string         `json:"customer_email"`
	RedirectURL     string         `json:"redirect_url"`
	ExpiresInSec    int            `json:"expires_in_seconds"`
	Metadata        map[string]any `json:"metadata"`
	PaymentLinkID   *string        `json:"-"`
	Label           string         `json:"label"`
	Message         string         `json:"message"`
}

func (s *Server) createInvoiceInternal(ctx context.Context, req createInvoiceReq) (*db.Invoice, int, string, error) {
	if strings.TrimSpace(req.Token) == "" {
		req.Token = "USDC"
	}
	tok, err := s.store.GetToken(strings.TrimSpace(req.Token))
	if err != nil {
		return nil, http.StatusNotFound, "token_not_found", fmt.Errorf("token %q not found", req.Token)
	}
	if !tok.Enabled {
		return nil, http.StatusBadRequest, "token_disabled", fmt.Errorf("token %s is disabled", tok.Symbol)
	}

	var amountAtomic int64
	var fiatUSD, exchangeRate *float64

	switch {
	case req.AmountAtomic > 0:
		amountAtomic = req.AmountAtomic
	case strings.TrimSpace(req.Amount) != "":
		parsed, err := solana.ParseDecimalToAtomic(req.Amount, tok.Decimals)
		if err != nil {
			return nil, http.StatusBadRequest, "invalid_amount", err
		}
		amountAtomic = parsed
	case req.FiatAmountUSD != nil && *req.FiatAmountUSD > 0:
		atomic, rate, err := s.oracle.ConvertUSDToAtomic(ctx, tok, *req.FiatAmountUSD)
		if err != nil {
			return nil, http.StatusBadGateway, "oracle_error", err
		}
		amountAtomic = atomic
		vFiat := *req.FiatAmountUSD
		fiatUSD = &vFiat
		exchangeRate = &rate
	default:
		return nil, http.StatusBadRequest, "validation_error", errors.New("provide one of: amount, amount_atomic, or fiat_amount_usd")
	}

	mode := strings.ToLower(strings.TrimSpace(req.PaymentMode))
	if mode == "" {
		mode = db.PaymentModeHybrid
	}
	if mode != db.PaymentModeHybrid && mode != db.PaymentModeReference && mode != db.PaymentModeDepositAddress {
		return nil, http.StatusBadRequest, "invalid_payment_mode", errors.New("payment_mode must be hybrid, reference, or deposit_address")
	}

	now := time.Now().UTC()
	ttl := s.cfg.DefaultInvoiceTTL
	if req.ExpiresInSec > 0 {
		ttl = time.Duration(req.ExpiresInSec) * time.Second
	}

	invID := "inv_" + uuid.NewString()[:12]
	var refPub *string
	var depAddr *string
	var depPrivEnc string
	var solanaPayURL string

	if mode == db.PaymentModeHybrid || mode == db.PaymentModeReference {
		refKP := solana.GenerateKeypair()
		pub := refKP.PublicKey().String()
		refPub = &pub
		label := req.Label
		if label == "" {
			label = s.store.GetBrandingSettings().StoreName
		}
		msg := req.Message
		if msg == "" {
			msg = "Invoice " + invID
		}
		memo := req.Memo
		if memo == "" {
			memo = invID
		}
		solanaPayURL = solana.BuildSolanaPayURL(s.cfg.TreasuryAddress, amountAtomic, tok, pub, label, msg, memo)
	}

	if mode == db.PaymentModeHybrid || mode == db.PaymentModeDepositAddress {
		depKP := solana.GenerateKeypair()
		pub := depKP.PublicKey().String()
		enc, err := crypto.EncryptAESGCM(s.cfg.MasterKey, []byte(depKP.PrivateKey))
		if err != nil {
			return nil, http.StatusInternalServerError, "crypto_error", errors.New("failed to encrypt deposit key")
		}
		depAddr = &pub
		depPrivEnc = enc
	}

	meta := req.Metadata
	if meta == nil {
		meta = map[string]any{}
	}

	inv := &db.Invoice{
		ID:                invID,
		PaymentLinkID:     req.PaymentLinkID,
		Status:            db.InvoiceStatusPending,
		PaymentMode:       mode,
		TokenID:           tok.ID,
		Token:             tok,
		AmountExpected:    amountAtomic,
		AmountReceived:    0,
		FiatAmountUSD:     fiatUSD,
		ExchangeRateUSD:   exchangeRate,
		RecipientAddress:  s.cfg.TreasuryAddress,
		ReferencePubkey:   refPub,
		DepositAddress:    depAddr,
		DepositPrivkeyEnc: depPrivEnc,
		SolanaPayURL:      solanaPayURL,
		Memo:              req.Memo,
		CustomerEmail:     req.CustomerEmail,
		RedirectURL:       req.RedirectURL,
		Metadata:          meta,
		ExpiresAt:         now.Add(ttl),
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	if err := s.store.CreateInvoice(inv); err != nil {
		return nil, http.StatusInternalServerError, "db_error", err
	}

	s.webhooks.Emit("invoice.created", inv)
	return inv, http.StatusCreated, "", nil
}

func (s *Server) invoiceResponse(inv *db.Invoice) map[string]any {
	resp := map[string]any{
		"invoice":      inv,
		"checkout_url": s.cfg.PublicBaseURL + "/checkout/" + inv.ID,
		"network":      s.cfg.Network,
		"branding":     s.store.GetBrandingSettings(),
	}
	if inv.Token != nil {
		resp["amount_expected_display"] = solana.FormatAtomic(inv.AmountExpected, inv.Token.Decimals)
		resp["amount_received_display"] = solana.FormatAtomic(inv.AmountReceived, inv.Token.Decimals)
	}
	return resp
}

func (s *Server) handleCreateInvoice(w http.ResponseWriter, r *http.Request) {
	var req createInvoiceReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	inv, status, code, err := s.createInvoiceInternal(r.Context(), req)
	if err != nil {
		writeError(w, status, code, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, s.invoiceResponse(inv))
}

func (s *Server) handleListInvoices(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.store.ListInvoices(status, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if list == nil {
		list = []db.Invoice{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": list})
}

func (s *Server) handleGetInvoice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	inv, err := s.store.GetInvoice(id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "invoice not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.invoiceResponse(inv))
}

func (s *Server) handleCancelInvoice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	inv, err := s.store.GetInvoice(id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "invoice not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if inv.Status != db.InvoiceStatusPending {
		writeError(w, http.StatusConflict, "invalid_state", "only pending invoices can be cancelled")
		return
	}
	if err := s.store.UpdateInvoiceStatus(inv.ID, db.InvoiceStatusCancelled, inv.AmountReceived, nil); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	inv.Status = db.InvoiceStatusCancelled
	s.sse.Publish(inv.ID, map[string]any{"event": "invoice.cancelled", "invoice": inv})
	writeJSON(w, http.StatusOK, s.invoiceResponse(inv))
}

func (s *Server) handleGetPublicCheckout(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	inv, err := s.store.GetInvoice(id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "invoice not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	resp := s.invoiceResponse(inv)
	if inv.FiatAmountUSD != nil && inv.Status == db.InvoiceStatusPending && inv.AmountReceived == 0 {
		if tokens, err := s.store.ListTokens(true); err == nil {
			resp["available_tokens"] = tokens
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSwitchCheckoutToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	inv, err := s.store.GetInvoice(id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "invoice not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if inv.Status != db.InvoiceStatusPending || inv.AmountReceived > 0 {
		writeError(w, http.StatusConflict, "invalid_state", "token can only be switched on unpaid pending invoices")
		return
	}
	if inv.FiatAmountUSD == nil || *inv.FiatAmountUSD <= 0 {
		writeError(w, http.StatusBadRequest, "not_fiat_invoice", "token switching is only supported on USD-denominated invoices")
		return
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Token) == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "token is required")
		return
	}
	tok, err := s.store.GetToken(strings.TrimSpace(req.Token))
	if err != nil || !tok.Enabled {
		writeError(w, http.StatusBadRequest, "token_unavailable", "selected token is not enabled")
		return
	}

	atomic, rate, err := s.oracle.ConvertUSDToAtomic(r.Context(), tok, *inv.FiatAmountUSD)
	if err != nil {
		writeError(w, http.StatusBadGateway, "oracle_error", err.Error())
		return
	}

	solanaPayURL := ""
	if inv.ReferencePubkey != nil && *inv.ReferencePubkey != "" {
		memo := inv.Memo
		if memo == "" {
			memo = inv.ID
		}
		solanaPayURL = solana.BuildSolanaPayURL(inv.RecipientAddress, atomic, tok, *inv.ReferencePubkey, s.store.GetBrandingSettings().StoreName, "Invoice "+inv.ID, memo)
	}

	if err := s.store.SwitchInvoiceToken(inv.ID, tok.ID, atomic, rate, solanaPayURL); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	fresh, err := s.store.GetInvoice(inv.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	resp := s.invoiceResponse(fresh)
	if tokens, err := s.store.ListTokens(true); err == nil {
		resp["available_tokens"] = tokens
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleExportInvoicesCSV(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	list, err := s.store.ListInvoicesWithPayments(status, 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="tobiru-invoices-%s.csv"`, time.Now().UTC().Format("2006-01-02")))

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"invoice_id", "status", "payment_mode", "token_symbol", "token_mint",
		"amount_expected", "amount_received", "fiat_amount_usd", "exchange_rate_usd",
		"tx_signatures", "memo", "customer_email", "created_at", "paid_at",
	})

	for _, inv := range list {
		sym, mint, dec := "", "", 6
		if inv.Token != nil {
			sym = inv.Token.Symbol
			mint = inv.Token.MintAddress
			dec = inv.Token.Decimals
		}
		fiatStr, rateStr, paidStr := "", "", ""
		if inv.FiatAmountUSD != nil {
			fiatStr = fmt.Sprintf("%.2f", *inv.FiatAmountUSD)
		}
		if inv.ExchangeRateUSD != nil {
			rateStr = fmt.Sprintf("%.6f", *inv.ExchangeRateUSD)
		}
		if inv.PaidAt != nil {
			paidStr = inv.PaidAt.UTC().Format(time.RFC3339)
		}
		sigs := make([]string, 0, len(inv.Payments))
		for _, p := range inv.Payments {
			sigs = append(sigs, p.TxSignature)
		}
		_ = cw.Write([]string{
			inv.ID, inv.Status, inv.PaymentMode, sym, mint,
			solana.FormatAtomic(inv.AmountExpected, dec),
			solana.FormatAtomic(inv.AmountReceived, dec),
			fiatStr, rateStr, strings.Join(sigs, ";"),
			inv.Memo, inv.CustomerEmail,
			inv.CreatedAt.UTC().Format(time.RFC3339), paidStr,
		})
	}
	cw.Flush()
}

func (s *Server) handleVerifyCheckoutTx(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	inv, err := s.store.GetInvoice(id)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "invoice not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	var req struct {
		Signature string `json:"signature"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.Signature) == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "signature is required")
		return
	}
	if s.watcher == nil {
		writeError(w, http.StatusServiceUnavailable, "watcher_unavailable", "chain watcher not initialized")
		return
	}
	matched, err := s.watcher.VerifySignature(r.Context(), inv, req.Signature)
	if err != nil {
		writeError(w, http.StatusBadRequest, "verify_failed", err.Error())
		return
	}
	fresh, _ := s.store.GetInvoice(id)
	if fresh != nil {
		inv = fresh
	}
	resp := s.invoiceResponse(inv)
	resp["verified"] = matched
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCheckoutSSE(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "sse_unsupported", "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, cancel := s.sse.Subscribe(id)
	defer cancel()

	// Initial heartbeat
	_, _ = fmt.Fprintf(w, "event: connected\ndata: {\"invoice_id\":%q}\n\n", id)
	flusher.Flush()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case msg, open := <-ch:
			if !open {
				return
			}
			_, _ = fmt.Fprintf(w, "event: update\ndata: %s\n\n", msg)
			flusher.Flush()
		}
	}
}
