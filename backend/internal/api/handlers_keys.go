package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/paymentgateway/solana-gateway/internal/crypto"
	"github.com/paymentgateway/solana-gateway/internal/db"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":                   "ok",
		"network":                  s.cfg.Network,
		"treasury_address":         s.cfg.TreasuryAddress,
		"spl_sweeper_fee_payer_ok": s.cfg.SweeperFeePayer != nil,
		"timestamp":                time.Now().UTC(),
	})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.store.GetDashboardStats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stats":                      stats,
		"network":                    s.cfg.Network,
		"treasury_address":           s.cfg.TreasuryAddress,
		"spl_sweeper_fee_payer_ok":   s.cfg.SweeperFeePayer != nil,
		"auto_swap_to_usdc":          s.cfg.AutoSwapToUSDC,
		"underpayment_tolerance_bps": s.cfg.UnderpaymentToleranceBP,
	})
}

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.store.ListAPIKeys()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if keys == nil {
		keys = []db.APIKey{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": keys})
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "API Key"
	}
	raw, prefix, hash, err := crypto.GenerateAPIKey(s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "crypto_error", err.Error())
		return
	}
	keyRec := &db.APIKey{
		ID:        "key_" + uuid.NewString()[:12],
		Name:      name,
		Prefix:    prefix,
		KeyHash:   hash,
		Role:      "admin",
		Active:    true,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.store.CreateAPIKey(keyRec); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"api_key": keyRec,
		"secret":  raw,
	})
}

func (s *Server) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.RevokeAPIKey(id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "api key not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": id})
}
