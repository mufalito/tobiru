package db

import (
	"database/sql"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type Store struct {
	DB *sql.DB
}

func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create db directory: %w", err)
		}
	}

	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)", path)
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Single open connection avoids SQLITE_BUSY under concurrent background workers.
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)

	if err := conn.Ping(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	s := &Store{DB: conn}
	if err := s.migrate(); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.DB.Close()
}

func (s *Store) migrate() error {
	raw, err := migrationsFS.ReadFile("migrations/001_init.sql")
	if err != nil {
		return err
	}
	if _, err = s.DB.Exec(string(raw)); err != nil {
		return err
	}
	// Idempotent column migration for Token-2022 support on existing DBs
	var hasCol int
	_ = s.DB.QueryRow(`SELECT COUNT(1) FROM pragma_table_info('tokens') WHERE name = 'token_program'`).Scan(&hasCol)
	if hasCol == 0 {
		if _, err := s.DB.Exec(`ALTER TABLE tokens ADD COLUMN token_program TEXT NOT NULL DEFAULT 'spl'`); err != nil {
			return fmt.Errorf("add tokens.token_program column: %w", err)
		}
	}

	// Settings key-value table for custom checkout branding
	if _, err := s.DB.Exec(`CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("create settings table: %w", err)
	}
	return nil
}

// SeedDefaultTokens inserts SOL and USDC for the configured network if not already present.
func (s *Store) SeedDefaultTokens(network string) error {
	now := time.Now().UTC()
	usdOne := 1.0

	var usdcMint string
	if network == "mainnet" {
		usdcMint = "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"
	} else {
		usdcMint = "4zMMC9srt5Ri5X14GAgXhaHii3GnPAEERYPJgZJDncDU"
	}

	defaults := []Token{
		{
			ID:          "tok_sol",
			Symbol:      "SOL",
			Name:        "Solana",
			MintAddress: NativeSOLMint,
			Decimals:    9,
			Network:     network,
			Enabled:     true,
			PriceMint:   "So11111111111111111111111111111111111111112",
			CreatedAt:   now,
		},
		{
			ID:            "tok_usdc",
			Symbol:        "USDC",
			Name:          "USD Coin",
			MintAddress:   usdcMint,
			Decimals:      6,
			Network:       network,
			Enabled:       true,
			PriceMint:     "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v",
			FixedUSDPrice: &usdOne,
			CreatedAt:     now,
		},
	}

	for _, tok := range defaults {
		var fixed sql.NullFloat64
		if tok.FixedUSDPrice != nil {
			fixed = sql.NullFloat64{Float64: *tok.FixedUSDPrice, Valid: true}
		}
		_, err := s.DB.Exec(`
			INSERT OR IGNORE INTO tokens
			(id, symbol, name, mint_address, decimals, network, enabled, price_mint, fixed_usd_price, logo_url, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			tok.ID, tok.Symbol, tok.Name, tok.MintAddress, tok.Decimals, tok.Network,
			boolToInt(tok.Enabled), tok.PriceMint, fixed, tok.LogoURL, formatTime(tok.CreatedAt),
		)
		if err != nil {
			return fmt.Errorf("seed token %s: %w", tok.Symbol, err)
		}
	}
	return nil
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(raw string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t, _ = time.Parse(time.RFC3339, raw)
	}
	return t
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
