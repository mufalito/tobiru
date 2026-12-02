package api

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/paymentgateway/solana-gateway/internal/db"
)

var hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"branding": s.store.GetBrandingSettings(),
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StoreName    *string `json:"store_name"`
		LogoURL      *string `json:"logo_url"`
		BrandColor   *string `json:"brand_color"`
		SupportEmail *string `json:"support_email"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	cur := s.store.GetBrandingSettings()
	if req.StoreName != nil {
		name := strings.TrimSpace(*req.StoreName)
		if name != "" {
			cur.StoreName = name
		}
	}
	if req.LogoURL != nil {
		cur.LogoURL = strings.TrimSpace(*req.LogoURL)
	}
	if req.BrandColor != nil {
		c := strings.TrimSpace(*req.BrandColor)
		if c != "" {
			if !hexColorRe.MatchString(c) {
				writeError(w, http.StatusBadRequest, "invalid_color", "brand_color must be a 6-digit hex color like #2563eb")
				return
			}
			cur.BrandColor = c
		}
	}
	if req.SupportEmail != nil {
		cur.SupportEmail = strings.TrimSpace(*req.SupportEmail)
	}

	if err := s.store.SaveBrandingSettings(cur); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"branding": db.BrandingSettings(cur),
	})
}
