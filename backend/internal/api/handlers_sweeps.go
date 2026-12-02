package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/paymentgateway/solana-gateway/internal/db"
)

func (s *Server) handleListSweeps(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	jobs, err := s.store.ListSweepJobs(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if jobs == nil {
		jobs = []db.SweepJob{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data":                     jobs,
		"network":                  s.cfg.Network,
		"spl_sweeper_fee_payer_ok": s.cfg.SweeperFeePayer != nil,
		"auto_swap_to_usdc":        s.cfg.AutoSwapToUSDC,
	})
}

func (s *Server) handleRetrySweep(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.RetrySweepJob(id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "sweep job not found or already confirmed")
			return
		}
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"queued": true, "id": id})
}
