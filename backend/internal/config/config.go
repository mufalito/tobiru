package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gagliardetto/solana-go"
	"github.com/joho/godotenv"
)

type Config struct {
	Network           string
	SolanaRPCURL      string
	ListenAddr        string
	PublicBaseURL     string
	TreasuryAddress   string
	MasterKey         []byte
	SweeperFeePayer   *solana.PrivateKey
	DatabasePath      string
	FrontendDir       string
	BootstrapAPIKey   string
	JupiterAPIKey     string
	CoinGeckoAPIKey   string
	WatcherInterval         time.Duration
	SweeperInterval         time.Duration
	SolanaCommitment        string
	DefaultInvoiceTTL       time.Duration
	UnderpaymentToleranceBP int
	AutoSwapToUSDC          bool
	AutoSwapSlippageBP      int
}

func Load() (*Config, error) {
	// Load .env from current dir or parent dir if present; ignore missing file
	_ = godotenv.Load(".env")
	_ = godotenv.Load("../.env")

	network := strings.ToLower(envOr("GATEWAY_NETWORK", "devnet"))
	if network != "devnet" && network != "mainnet" {
		return nil, fmt.Errorf("GATEWAY_NETWORK must be 'devnet' or 'mainnet', got %q", network)
	}

	defaultRPC := "https://api.devnet.solana.com"
	if network == "mainnet" {
		defaultRPC = "https://api.mainnet-beta.solana.com"
	}

	rpcURL := envOr("SOLANA_RPC_URL", defaultRPC)
	listenAddr := envOr("LISTEN_ADDR", ":8080")
	publicBaseURL := strings.TrimRight(envOr("PUBLIC_BASE_URL", "http://localhost:8080"), "/")
	dbPath := envOr("DATABASE_PATH", "./data/gateway.db")
	frontendDir := os.Getenv("FRONTEND_DIR")
	if frontendDir == "" {
		// Auto-detect ../frontend or ./frontend if present
		for _, candidate := range []string{"../frontend", "./frontend"} {
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				frontendDir = candidate
				break
			}
		}
	}

	masterKey, err := loadOrGenerateMasterKey(os.Getenv("MASTER_ENCRYPTION_KEY"), filepath.Dir(dbPath))
	if err != nil {
		return nil, err
	}

	treasury := strings.TrimSpace(os.Getenv("TREASURY_ADDRESS"))
	if treasury == "" {
		if network == "mainnet" {
			return nil, fmt.Errorf("TREASURY_ADDRESS is required on mainnet")
		}
		treasury, err = loadOrGenerateDevTreasury(filepath.Dir(dbPath))
		if err != nil {
			return nil, err
		}
	} else {
		if _, err := solana.PublicKeyFromBase58(treasury); err != nil {
			return nil, fmt.Errorf("invalid TREASURY_ADDRESS %q: %w", treasury, err)
		}
	}

	var feePayer *solana.PrivateKey
	if rawFeePayer := strings.TrimSpace(os.Getenv("SWEEPER_FEE_PAYER_KEY")); rawFeePayer != "" {
		pk, err := solana.PrivateKeyFromBase58(rawFeePayer)
		if err != nil {
			return nil, fmt.Errorf("invalid SWEEPER_FEE_PAYER_KEY: %w", err)
		}
		feePayer = &pk
	}

	watcherInterval, err := parseDurationEnv("WATCHER_INTERVAL", 3*time.Second)
	if err != nil {
		return nil, err
	}
	sweeperInterval, err := parseDurationEnv("SWEEPER_INTERVAL", 15*time.Second)
	if err != nil {
		return nil, err
	}
	defaultTTL, err := parseDurationEnv("DEFAULT_INVOICE_TTL", 30*time.Minute)
	if err != nil {
		return nil, err
	}

	commitment := strings.ToLower(envOr("SOLANA_COMMITMENT", "confirmed"))
	if commitment != "confirmed" && commitment != "finalized" {
		return nil, fmt.Errorf("SOLANA_COMMITMENT must be 'confirmed' or 'finalized', got %q", commitment)
	}

	toleranceBP := parseIntEnv("UNDERPAYMENT_TOLERANCE_BPS", 50)
	if toleranceBP < 0 || toleranceBP > 1000 {
		return nil, fmt.Errorf("UNDERPAYMENT_TOLERANCE_BPS must be between 0 and 1000, got %d", toleranceBP)
	}
	autoSwap := strings.EqualFold(envOr("AUTO_SWAP_TO_USDC", "false"), "true")
	slippageBP := parseIntEnv("AUTO_SWAP_SLIPPAGE_BPS", 100)
	if slippageBP <= 0 || slippageBP > 2000 {
		slippageBP = 100
	}

	return &Config{
		Network:                 network,
		SolanaRPCURL:            rpcURL,
		ListenAddr:              listenAddr,
		PublicBaseURL:           publicBaseURL,
		TreasuryAddress:         treasury,
		MasterKey:               masterKey,
		SweeperFeePayer:         feePayer,
		DatabasePath:            dbPath,
		FrontendDir:             frontendDir,
		BootstrapAPIKey:         strings.TrimSpace(os.Getenv("BOOTSTRAP_API_KEY")),
		JupiterAPIKey:           strings.TrimSpace(os.Getenv("JUPITER_API_KEY")),
		CoinGeckoAPIKey:         strings.TrimSpace(os.Getenv("COINGECKO_API_KEY")),
		WatcherInterval:         watcherInterval,
		SweeperInterval:         sweeperInterval,
		SolanaCommitment:        commitment,
		DefaultInvoiceTTL:       defaultTTL,
		UnderpaymentToleranceBP: toleranceBP,
		AutoSwapToUSDC:          autoSwap,
		AutoSwapSlippageBP:      slippageBP,
	}, nil
}

func parseIntEnv(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func parseDurationEnv(key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid duration for %s=%q: %w", key, raw, err)
	}
	return d, nil
}

func loadOrGenerateMasterKey(hexKey, dataDir string) ([]byte, error) {
	if strings.TrimSpace(hexKey) != "" {
		b, err := hex.DecodeString(strings.TrimSpace(hexKey))
		if err != nil {
			return nil, fmt.Errorf("MASTER_ENCRYPTION_KEY must be hex-encoded: %w", err)
		}
		if len(b) != 32 {
			return nil, fmt.Errorf("MASTER_ENCRYPTION_KEY must be 32 bytes (64 hex chars), got %d bytes", len(b))
		}
		return b, nil
	}

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	keyFile := filepath.Join(dataDir, ".gateway_master.key")
	if data, err := os.ReadFile(keyFile); err == nil {
		b, err := hex.DecodeString(strings.TrimSpace(string(data)))
		if err == nil && len(b) == 32 {
			return b, nil
		}
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.WriteFile(keyFile, []byte(hex.EncodeToString(key)), 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

func loadOrGenerateDevTreasury(dataDir string) (string, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", err
	}
	walletFile := filepath.Join(dataDir, ".devnet_treasury.pubkey")
	if data, err := os.ReadFile(walletFile); err == nil {
		pub := strings.TrimSpace(string(data))
		if _, err := solana.PublicKeyFromBase58(pub); err == nil {
			return pub, nil
		}
	}
	kp := solana.NewWallet()
	pub := kp.PublicKey().String()
	_ = os.WriteFile(walletFile, []byte(pub), 0o600)
	_ = os.WriteFile(filepath.Join(dataDir, ".devnet_treasury.privkey"), []byte(kp.PrivateKey.String()), 0o600)
	return pub, nil
}
