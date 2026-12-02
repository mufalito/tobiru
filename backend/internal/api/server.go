package api

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"github.com/paymentgateway/solana-gateway/internal/config"
	"github.com/paymentgateway/solana-gateway/internal/db"
	"github.com/paymentgateway/solana-gateway/internal/oracle"
	"github.com/paymentgateway/solana-gateway/internal/solana"
	"github.com/paymentgateway/solana-gateway/internal/sse"
	"github.com/paymentgateway/solana-gateway/internal/webhooks"
)

type Server struct {
	cfg      *config.Config
	store    *db.Store
	solana   *solana.Client
	watcher  *solana.Watcher
	oracle   *oracle.Oracle
	webhooks *webhooks.Dispatcher
	sse      *sse.Broker
	logger   *slog.Logger
	mux      *http.ServeMux
}

func NewServer(
	cfg *config.Config,
	store *db.Store,
	solClient *solana.Client,
	orc *oracle.Oracle,
	wh *webhooks.Dispatcher,
	broker *sse.Broker,
	logger *slog.Logger,
) *Server {
	s := &Server{
		cfg:      cfg,
		store:    store,
		solana:   solClient,
		oracle:   orc,
		webhooks: wh,
		sse:      broker,
		logger:   logger,
		mux:      http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func (s *Server) SetWatcher(w *solana.Watcher) {
	s.watcher = w
}

func (s *Server) Handler() http.Handler {
	return s.withRecovery(s.withCORS(s.mux))
}

func (s *Server) registerRoutes() {
	// Health, Docs & Stats
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /docs", s.handleDocs)
	s.mux.HandleFunc("GET /openapi.json", s.handleOpenAPISpec)
	s.mux.HandleFunc("GET /v1/stats", s.requireAPIKey(s.handleStats))

	// Tokens & Quotes
	s.mux.HandleFunc("GET /v1/tokens", s.handleListTokens)
	s.mux.HandleFunc("POST /v1/tokens", s.requireAPIKey(s.withIdempotency(s.handleCreateToken)))
	s.mux.HandleFunc("PATCH /v1/tokens/{id}", s.requireAPIKey(s.handleUpdateToken))
	s.mux.HandleFunc("DELETE /v1/tokens/{id}", s.requireAPIKey(s.handleDeleteToken))
	s.mux.HandleFunc("GET /v1/quote", s.handleQuote)

	// Invoices (Authenticated)
	s.mux.HandleFunc("GET /v1/invoices", s.requireAPIKey(s.handleListInvoices))
	s.mux.HandleFunc("GET /v1/invoices/export.csv", s.requireAPIKey(s.handleExportInvoicesCSV))
	s.mux.HandleFunc("POST /v1/invoices", s.requireAPIKey(s.withIdempotency(s.handleCreateInvoice)))
	s.mux.HandleFunc("GET /v1/invoices/{id}", s.requireAPIKey(s.handleGetInvoice))
	s.mux.HandleFunc("POST /v1/invoices/{id}/cancel", s.requireAPIKey(s.handleCancelInvoice))

	// Public Hosted Checkout & SSE
	s.mux.HandleFunc("GET /v1/checkout/{id}", s.handleGetPublicCheckout)
	s.mux.HandleFunc("GET /v1/checkout/{id}/events", s.handleCheckoutSSE)
	s.mux.HandleFunc("POST /v1/checkout/{id}/verify", s.handleVerifyCheckoutTx)
	s.mux.HandleFunc("POST /v1/checkout/{id}/token", s.handleSwitchCheckoutToken)

	// Sweeper Jobs
	s.mux.HandleFunc("GET /v1/sweeps", s.requireAPIKey(s.handleListSweeps))
	s.mux.HandleFunc("POST /v1/sweeps/{id}/retry", s.requireAPIKey(s.handleRetrySweep))

	// Payment Links
	s.mux.HandleFunc("GET /v1/payment_links", s.requireAPIKey(s.handleListPaymentLinks))
	s.mux.HandleFunc("POST /v1/payment_links", s.requireAPIKey(s.withIdempotency(s.handleCreatePaymentLink)))
	s.mux.HandleFunc("PATCH /v1/payment_links/{id}", s.requireAPIKey(s.handleUpdatePaymentLink))
	s.mux.HandleFunc("GET /v1/pay/{slug}", s.handleGetPublicPaymentLink)
	s.mux.HandleFunc("POST /v1/pay/{slug}", s.handleInstantiatePaymentLink)

	// Webhooks
	s.mux.HandleFunc("GET /v1/webhooks", s.requireAPIKey(s.handleListWebhooks))
	s.mux.HandleFunc("POST /v1/webhooks", s.requireAPIKey(s.withIdempotency(s.handleCreateWebhook)))
	s.mux.HandleFunc("DELETE /v1/webhooks/{id}", s.requireAPIKey(s.handleDeleteWebhook))
	s.mux.HandleFunc("POST /v1/webhooks/{id}/test", s.requireAPIKey(s.handleTestWebhook))
	s.mux.HandleFunc("GET /v1/webhooks/{id}/deliveries", s.requireAPIKey(s.handleListWebhookDeliveries))

	// API Keys & Settings
	s.mux.HandleFunc("GET /v1/api_keys", s.requireAPIKey(s.handleListAPIKeys))
	s.mux.HandleFunc("POST /v1/api_keys", s.requireAPIKey(s.handleCreateAPIKey))
	s.mux.HandleFunc("DELETE /v1/api_keys/{id}", s.requireAPIKey(s.handleRevokeAPIKey))
	s.mux.HandleFunc("GET /v1/settings", s.handleGetSettings)
	s.mux.HandleFunc("PATCH /v1/settings", s.requireAPIKey(s.handleUpdateSettings))

	// Optional static frontend serving (completely decoupled from API)
	if s.cfg.FrontendDir != "" {
		if info, err := os.Stat(s.cfg.FrontendDir); err == nil && info.IsDir() {
			s.registerFrontendRoutes(s.cfg.FrontendDir)
		}
	}
}

func (s *Server) registerFrontendRoutes(dir string) {
	checkoutHTML := filepath.Join(dir, "checkout", "index.html")
	dashboardHTML := filepath.Join(dir, "dashboard", "index.html")
	fs := http.FileServer(http.Dir(dir))

	s.mux.HandleFunc("GET /checkout/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if id == "checkout.js" || id == "index.html" {
			fs.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, checkoutHTML)
	})
	s.mux.HandleFunc("GET /pay/{slug}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, checkoutHTML)
	})
	s.mux.HandleFunc("GET /dashboard", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/dashboard/", http.StatusFound)
	})
	s.mux.HandleFunc("GET /dashboard/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, dashboardHTML)
	})

	s.mux.Handle("GET /", fs)
}
