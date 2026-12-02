package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/paymentgateway/solana-gateway/internal/crypto"
	"github.com/paymentgateway/solana-gateway/internal/db"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key, Idempotency-Key")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.logger.Error("http panic recovered", "panic", rec, "path", r.URL.Path)
				writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAPIKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rawKey := strings.TrimSpace(r.Header.Get("X-API-Key"))
		if rawKey == "" {
			auth := strings.TrimSpace(r.Header.Get("Authorization"))
			if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
				rawKey = strings.TrimSpace(auth[7:])
			}
		}
		if rawKey == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing API key (provide Authorization: Bearer <key> or X-API-Key)")
			return
		}

		hash := crypto.HashAPIKey(rawKey)
		keyRec, err := s.store.GetAPIKeyByHash(hash)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				writeError(w, http.StatusUnauthorized, "invalid_api_key", "invalid or revoked API key")
				return
			}
			writeError(w, http.StatusInternalServerError, "db_error", "failed to validate api key")
			return
		}
		s.store.TouchAPIKey(keyRec.ID)
		next(w, r)
	}
}

type responseRecorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (rr *responseRecorder) WriteHeader(code int) {
	rr.status = code
	rr.ResponseWriter.WriteHeader(code)
}

func (rr *responseRecorder) Write(p []byte) (int, error) {
	rr.body.Write(p)
	return rr.ResponseWriter.Write(p)
}

// withIdempotency caches POST responses keyed by the Idempotency-Key header for 24 hours.
func (s *Server) withIdempotency(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if idemKey == "" || r.Method != http.MethodPost {
			next(w, r)
			return
		}

		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "failed to read request body")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		reqHashSum := sha256.Sum256(bodyBytes)
		reqHash := hex.EncodeToString(reqHashSum[:])

		existing, err := s.store.GetIdempotencyRecord(idemKey)
		if err == nil {
			if existing.Method != r.Method || existing.Path != r.URL.Path || existing.RequestHash != reqHash {
				writeError(w, http.StatusConflict, "idempotency_conflict", "Idempotency-Key already used with different request parameters")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Idempotency-Replayed", "true")
			w.WriteHeader(existing.ResponseStatus)
			_, _ = w.Write([]byte(existing.ResponseBody))
			return
		}

		rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
		next(rec, r)

		if rec.status >= 200 && rec.status < 500 {
			now := time.Now().UTC()
			_ = s.store.SaveIdempotencyRecord(&db.IdempotencyRecord{
				Key:            idemKey,
				Method:         r.Method,
				Path:           r.URL.Path,
				RequestHash:    reqHash,
				ResponseStatus: rec.status,
				ResponseBody:   rec.body.String(),
				CreatedAt:      now,
				ExpiresAt:      now.Add(24 * time.Hour),
			})
		}
	}
}
