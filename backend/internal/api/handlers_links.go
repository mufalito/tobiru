package api

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/paymentgateway/solana-gateway/internal/db"
	"github.com/paymentgateway/solana-gateway/internal/solana"
)

var slugSanitizer = regexp.MustCompile(`[^a-z0-9-]+`)

type createPaymentLinkReq struct {
	Slug            string         `json:"slug"`
	Title           string         `json:"title"`
	Description     string         `json:"description"`
	AmountMode      string         `json:"amount_mode"`
	Amount          string         `json:"amount"`
	AmountAtomic    int64          `json:"amount_atomic"`
	FiatAmountUSD   *float64       `json:"fiat_amount_usd"`
	AllowedTokenIDs []string       `json:"allowed_token_ids"`
	PaymentMode     string         `json:"payment_mode"`
	RedirectURL     string         `json:"redirect_url"`
	Metadata        map[string]any `json:"metadata"`
}

func (s *Server) handleListPaymentLinks(w http.ResponseWriter, r *http.Request) {
	links, err := s.store.ListPaymentLinks()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if links == nil {
		links = []db.PaymentLink{}
	}
	out := make([]map[string]any, 0, len(links))
	for _, pl := range links {
		out = append(out, map[string]any{
			"payment_link": pl,
			"url":          s.cfg.PublicBaseURL + "/pay/" + pl.Slug,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": out})
}

func (s *Server) handleCreatePaymentLink(w http.ResponseWriter, r *http.Request) {
	var req createPaymentLinkReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		writeError(w, http.StatusBadRequest, "validation_error", "title is required")
		return
	}

	slug := strings.ToLower(strings.TrimSpace(req.Slug))
	if slug == "" {
		slug = slugSanitizer.ReplaceAllString(strings.ToLower(req.Title), "-")
		slug = strings.Trim(slug, "-")
		if slug == "" {
			slug = "pay"
		}
		slug = slug + "-" + uuid.NewString()[:6]
	} else {
		slug = slugSanitizer.ReplaceAllString(slug, "-")
		slug = strings.Trim(slug, "-")
	}

	amountMode := strings.ToLower(strings.TrimSpace(req.AmountMode))
	if amountMode == "" {
		if req.FiatAmountUSD != nil && *req.FiatAmountUSD > 0 {
			amountMode = db.AmountModeFixedUSD
		} else if req.AmountAtomic > 0 || req.Amount != "" {
			amountMode = db.AmountModeFixedToken
		} else {
			amountMode = db.AmountModeOpen
		}
	}

	allowed := req.AllowedTokenIDs
	if len(allowed) == 0 {
		tokens, err := s.store.ListTokens(true)
		if err == nil {
			for _, t := range tokens {
				allowed = append(allowed, t.ID)
			}
		}
	}

	var amountAtomic int64
	if amountMode == db.AmountModeFixedToken {
		if req.AmountAtomic > 0 {
			amountAtomic = req.AmountAtomic
		} else if req.Amount != "" && len(allowed) > 0 {
			tok, err := s.store.GetToken(allowed[0])
			if err != nil {
				writeError(w, http.StatusBadRequest, "token_not_found", "primary allowed token not found")
				return
			}
			v, err := solana.ParseDecimalToAtomic(req.Amount, tok.Decimals)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid_amount", err.Error())
				return
			}
			amountAtomic = v
		} else {
			writeError(w, http.StatusBadRequest, "validation_error", "fixed_token links require amount or amount_atomic")
			return
		}
	} else if amountMode == db.AmountModeFixedUSD {
		if req.FiatAmountUSD == nil || *req.FiatAmountUSD <= 0 {
			writeError(w, http.StatusBadRequest, "validation_error", "fixed_usd links require positive fiat_amount_usd")
			return
		}
	}

	payMode := strings.ToLower(strings.TrimSpace(req.PaymentMode))
	if payMode == "" {
		payMode = db.PaymentModeHybrid
	}

	meta := req.Metadata
	if meta == nil {
		meta = map[string]any{}
	}

	pl := &db.PaymentLink{
		ID:              "plink_" + uuid.NewString()[:12],
		Slug:            slug,
		Title:           req.Title,
		Description:     strings.TrimSpace(req.Description),
		AmountMode:      amountMode,
		AmountAtomic:    amountAtomic,
		FiatAmountUSD:   req.FiatAmountUSD,
		AllowedTokenIDs: allowed,
		PaymentMode:     payMode,
		Active:          true,
		RedirectURL:     strings.TrimSpace(req.RedirectURL),
		Metadata:        meta,
		CreatedAt:       time.Now().UTC(),
	}
	if err := s.store.CreatePaymentLink(pl); err != nil {
		writeError(w, http.StatusConflict, "link_exists", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"payment_link": pl,
		"url":          s.cfg.PublicBaseURL + "/pay/" + pl.Slug,
	})
}

func (s *Server) handleUpdatePaymentLink(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Active bool `json:"active"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	pl, err := s.store.SetPaymentLinkActive(id, req.Active)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "payment link not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"payment_link": pl,
		"url":          s.cfg.PublicBaseURL + "/pay/" + pl.Slug,
	})
}

func (s *Server) handleGetPublicPaymentLink(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	pl, err := s.store.GetPaymentLink(slug)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "payment link not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if !pl.Active {
		writeError(w, http.StatusGone, "link_inactive", "this payment link is no longer active")
		return
	}

	var allowedTokens []db.Token
	for _, tid := range pl.AllowedTokenIDs {
		if tok, err := s.store.GetToken(tid); err == nil && tok.Enabled {
			allowedTokens = append(allowedTokens, *tok)
		}
	}
	if len(allowedTokens) == 0 {
		allowedTokens, _ = s.store.ListTokens(true)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"payment_link": pl,
		"tokens":       allowedTokens,
		"network":      s.cfg.Network,
		"branding":     s.store.GetBrandingSettings(),
	})
}

type instantiateLinkReq struct {
	Token         string   `json:"token"`
	Amount        string   `json:"amount"`
	FiatAmountUSD *float64 `json:"fiat_amount_usd"`
	CustomerEmail string   `json:"customer_email"`
}

func (s *Server) handleInstantiatePaymentLink(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	pl, err := s.store.GetPaymentLink(slug)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "payment link not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if !pl.Active {
		writeError(w, http.StatusGone, "link_inactive", "this payment link is inactive")
		return
	}

	var req instantiateLinkReq
	_ = decodeJSON(r, &req)

	tokenChoice := strings.TrimSpace(req.Token)
	if tokenChoice == "" && len(pl.AllowedTokenIDs) > 0 {
		tokenChoice = pl.AllowedTokenIDs[0]
	}

	invReq := createInvoiceReq{
		Token:         tokenChoice,
		PaymentMode:   pl.PaymentMode,
		CustomerEmail: req.CustomerEmail,
		RedirectURL:   pl.RedirectURL,
		Metadata:      pl.Metadata,
		PaymentLinkID: &pl.ID,
		Label:         pl.Title,
		Message:       pl.Description,
	}

	switch pl.AmountMode {
	case db.AmountModeFixedToken:
		invReq.AmountAtomic = pl.AmountAtomic
	case db.AmountModeFixedUSD:
		invReq.FiatAmountUSD = pl.FiatAmountUSD
	case db.AmountModeOpen:
		invReq.Amount = req.Amount
		invReq.FiatAmountUSD = req.FiatAmountUSD
	}

	inv, status, code, err := s.createInvoiceInternal(r.Context(), invReq)
	if err != nil {
		writeError(w, status, code, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, s.invoiceResponse(inv))
}
