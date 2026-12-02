package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/paymentgateway/solana-gateway/internal/api"
	"github.com/paymentgateway/solana-gateway/internal/config"
	"github.com/paymentgateway/solana-gateway/internal/crypto"
	"github.com/paymentgateway/solana-gateway/internal/db"
	"github.com/paymentgateway/solana-gateway/internal/oracle"
	"github.com/paymentgateway/solana-gateway/internal/solana"
	"github.com/paymentgateway/solana-gateway/internal/sse"
	"github.com/paymentgateway/solana-gateway/internal/webhooks"
)

type eventBridge struct {
	wh  *webhooks.Dispatcher
	sse *sse.Broker
}

func (b *eventBridge) EmitWebhook(eventType string, data any) {
	b.wh.Emit(eventType, data)
}

func (b *eventBridge) PublishInvoiceUpdate(invoiceID string, payload any) {
	b.sse.Publish(invoiceID, payload)
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load config", "err", err)
		os.Exit(1)
	}

	store, err := db.Open(cfg.DatabasePath)
	if err != nil {
		logger.Error("failed to open sqlite db", "err", err)
		os.Exit(1)
	}
	defer store.Close()

	if err := store.SeedDefaultTokens(cfg.Network); err != nil {
		logger.Error("failed to seed default tokens", "err", err)
		os.Exit(1)
	}

	if err := bootstrapAdminKey(store, cfg, logger); err != nil {
		logger.Error("failed to bootstrap admin api key", "err", err)
		os.Exit(1)
	}

	solClient := solana.NewClient(cfg.SolanaRPCURL, cfg.SolanaCommitment)
	priceOracle := oracle.New(cfg.JupiterAPIKey, cfg.CoinGeckoAPIKey)
	whDispatcher := webhooks.NewDispatcher(store, logger)
	sseBroker := sse.NewBroker()
	bridge := &eventBridge{wh: whDispatcher, sse: sseBroker}

	watcher := solana.NewWatcher(store, solClient, bridge, cfg.WatcherInterval, cfg.UnderpaymentToleranceBP, logger)
	sweeper := solana.NewSweeper(store, solClient, bridge, cfg.TreasuryAddress, cfg.MasterKey, cfg.SweeperFeePayer, cfg.SweeperInterval, solana.SweeperOptions{
		Network:        cfg.Network,
		AutoSwapToUSDC: cfg.AutoSwapToUSDC,
		SlippageBP:     cfg.AutoSwapSlippageBP,
		JupiterAPIKey:  cfg.JupiterAPIKey,
	}, logger)

	srv := api.NewServer(cfg, store, solClient, priceOracle, whDispatcher, sseBroker, logger)
	srv.SetWatcher(watcher)
	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go watcher.Run(ctx)
	go sweeper.Run(ctx)
	go whDispatcher.Run(ctx)

	go func() {
		logger.Info("tobiru listening",
			"addr", cfg.ListenAddr,
			"network", cfg.Network,
			"treasury", cfg.TreasuryAddress,
			"dashboard", cfg.PublicBaseURL+"/dashboard/",
		)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server error", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down gracefully...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutdownCtx)
}

func bootstrapAdminKey(store *db.Store, cfg *config.Config, logger *slog.Logger) error {
	count, err := store.CountAPIKeys()
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	var rawKey, prefix, hash string
	if cfg.BootstrapAPIKey != "" {
		rawKey = cfg.BootstrapAPIKey
		prefix = rawKey
		if len(prefix) > 14 {
			prefix = rawKey[:14]
		}
		hash = crypto.HashAPIKey(rawKey)
	} else {
		rawKey, prefix, hash, err = crypto.GenerateAPIKey(cfg.Network)
		if err != nil {
			return err
		}
	}

	rec := &db.APIKey{
		ID:        "key_" + uuid.NewString()[:12],
		Name:      "Initial Admin Key",
		Prefix:    prefix,
		KeyHash:   hash,
		Role:      "admin",
		Active:    true,
		CreatedAt: time.Now().UTC(),
	}
	if err := store.CreateAPIKey(rec); err != nil {
		return err
	}

	fmt.Println("==================================================================")
	fmt.Println("  TOBIRU — INITIAL ADMIN API KEY (save this now!)")
	fmt.Printf("  API Key:   %s\n", rawKey)
	fmt.Printf("  Dashboard: %s/dashboard/\n", cfg.PublicBaseURL)
	fmt.Printf("  Treasury:  %s (%s)\n", cfg.TreasuryAddress, cfg.Network)
	fmt.Println("==================================================================")
	logger.Info("bootstrapped initial admin API key", "prefix", prefix)
	return nil
}
