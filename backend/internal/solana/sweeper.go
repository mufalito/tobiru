package solana

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"time"

	sol "github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/programs/system"
	"github.com/paymentgateway/solana-gateway/internal/crypto"
	"github.com/paymentgateway/solana-gateway/internal/db"
)

const solTransferFeeLamports = uint64(5000)

type SweeperOptions struct {
	Network        string
	AutoSwapToUSDC bool
	SlippageBP     int
	JupiterAPIKey  string
}

type Sweeper struct {
	store           *db.Store
	client          *Client
	sink            EventSink
	treasuryAddress string
	masterKey       []byte
	feePayer        *sol.PrivateKey
	interval        time.Duration
	opts            SweeperOptions
	jupiter         *JupiterSwapper
	logger          *slog.Logger
}

func NewSweeper(
	store *db.Store,
	client *Client,
	sink EventSink,
	treasuryAddress string,
	masterKey []byte,
	feePayer *sol.PrivateKey,
	interval time.Duration,
	opts SweeperOptions,
	logger *slog.Logger,
) *Sweeper {
	var jup *JupiterSwapper
	if opts.AutoSwapToUSDC {
		jup = NewJupiterSwapper(opts.JupiterAPIKey)
	}
	return &Sweeper{
		store:           store,
		client:          client,
		sink:            sink,
		treasuryAddress: treasuryAddress,
		masterKey:       masterKey,
		feePayer:        feePayer,
		interval:        interval,
		opts:            opts,
		jupiter:         jup,
		logger:          logger,
	}
}

func (s *Sweeper) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	s.logger.Info("auto-sweeper started",
		"interval", s.interval.String(),
		"spl_fee_payer_configured", s.feePayer != nil,
		"auto_swap_to_usdc", s.opts.AutoSwapToUSDC,
	)
	for {
		select {
		case <-ctx.Done():
			s.logger.Info("auto-sweeper stopped")
			return
		case <-ticker.C:
			s.processJobs(ctx)
		}
	}
}

func (s *Sweeper) processJobs(ctx context.Context) {
	jobs, err := s.store.ListDueSweepJobs(time.Now().UTC(), 10)
	if err != nil {
		s.logger.Error("sweeper list jobs failed", "err", err)
		return
	}
	for _, job := range jobs {
		s.executeJob(ctx, job)
	}
}

func (s *Sweeper) executeJob(ctx context.Context, job db.SweepJob) {
	inv, err := s.store.GetInvoice(job.InvoiceID)
	if err != nil || inv.Token == nil || inv.DepositPrivkeyEnc == "" {
		_ = s.store.UpdateSweepJob(job.ID, db.SweepStatusFailed, "", "missing invoice or encrypted key", job.Attempts+1, time.Now().UTC().Add(5*time.Minute))
		return
	}

	rawKey, err := crypto.DecryptAESGCM(s.masterKey, inv.DepositPrivkeyEnc)
	if err != nil {
		_ = s.store.UpdateSweepJob(job.ID, db.SweepStatusFailed, "", fmt.Sprintf("decrypt key: %v", err), job.Attempts+1, time.Now().UTC().Add(5*time.Minute))
		return
	}
	defer func() {
		for i := range rawKey {
			rawKey[i] = 0
		}
	}()

	depositKey := sol.PrivateKey(rawKey)
	treasuryPub, err := sol.PublicKeyFromBase58(s.treasuryAddress)
	if err != nil {
		_ = s.store.UpdateSweepJob(job.ID, db.SweepStatusFailed, "", "invalid treasury address", job.Attempts+1, time.Now().UTC().Add(5*time.Minute))
		return
	}

	var sigStr string
	// Optional Jupiter Auto-Swap to USDC (Mainnet only, non-USDC tokens)
	if s.opts.AutoSwapToUSDC && s.jupiter != nil && s.opts.Network == "mainnet" && inv.Token.MintAddress != mainnetUSDCMint {
		sigStr, err = s.sweepViaJupiterToUSDC(ctx, depositKey, treasuryPub, inv.Token)
		if err != nil {
			s.logger.Warn("jupiter auto-swap failed, falling back to direct sweep", "job_id", job.ID, "err", err)
			sigStr = ""
		}
	}

	if sigStr == "" {
		if inv.Token.MintAddress == db.NativeSOLMint {
			sigStr, err = s.sweepSOL(ctx, depositKey, treasuryPub)
		} else {
			if s.feePayer == nil {
				_ = s.store.UpdateSweepJob(job.ID, db.SweepStatusPausedNoFeePayer, "", "SWEEPER_FEE_PAYER_KEY not configured for SPL sweep", job.Attempts, time.Now().UTC().Add(10*time.Minute))
				return
			}
			mintPub, mErr := sol.PublicKeyFromBase58(inv.Token.MintAddress)
			if mErr != nil {
				err = mErr
			} else {
				tokenProg := TokenProgramPubkey(inv.Token.TokenProgram)
				sigStr, err = s.sweepSPL(ctx, depositKey, *s.feePayer, treasuryPub, mintPub, tokenProg, uint8(inv.Token.Decimals))
			}
		}
	}

	if err != nil {
		attempts := job.Attempts + 1
		backoff := time.Duration(attempts*attempts) * 30 * time.Second
		if backoff > 30*time.Minute {
			backoff = 30 * time.Minute
		}
		_ = s.store.UpdateSweepJob(job.ID, db.SweepStatusFailed, "", err.Error(), attempts, time.Now().UTC().Add(backoff))
		s.logger.Warn("sweep failed", "job_id", job.ID, "attempts", attempts, "err", err)
		s.sink.EmitWebhook("sweep.failed", map[string]any{
			"sweep_job_id": job.ID,
			"invoice_id":   job.InvoiceID,
			"error":        err.Error(),
		})
		return
	}

	_ = s.store.UpdateSweepJob(job.ID, db.SweepStatusConfirmed, sigStr, "", job.Attempts+1, time.Now().UTC())
	s.logger.Info("sweep completed", "job_id", job.ID, "invoice_id", job.InvoiceID, "tx", sigStr)
	s.sink.EmitWebhook("sweep.completed", map[string]any{
		"sweep_job_id":    job.ID,
		"invoice_id":      job.InvoiceID,
		"deposit_address": job.DepositAddress,
		"token_id":        job.TokenID,
		"tx_signature":    sigStr,
	})
}

func (s *Sweeper) sweepViaJupiterToUSDC(ctx context.Context, depositKey sol.PrivateKey, treasury sol.PublicKey, tok *db.Token) (string, error) {
	usdcMint := sol.MustPublicKeyFromBase58(mainnetUSDCMint)
	treasuryUSDCATA, err := FindATA(treasury, usdcMint)
	if err != nil {
		return "", err
	}

	var amount uint64
	if tok.MintAddress == db.NativeSOLMint {
		balRes, err := s.client.RPC.GetBalance(ctx, depositKey.PublicKey(), s.client.Commitment)
		if err != nil {
			return "", err
		}
		// Keep a small fee buffer (~0.002 SOL) for Jupiter swap compute + priority fee
		const swapFeeReserve = uint64(2_000_000)
		if balRes.Value <= swapFeeReserve {
			return "", fmt.Errorf("sol balance %d too small for jupiter swap fee reserve", balRes.Value)
		}
		amount = balRes.Value - swapFeeReserve
	} else {
		mintPub, err := sol.PublicKeyFromBase58(tok.MintAddress)
		if err != nil {
			return "", err
		}
		depATA, err := FindATAForProgram(depositKey.PublicKey(), mintPub, TokenProgramPubkey(tok.TokenProgram))
		if err != nil {
			return "", err
		}
		balRes, err := s.client.RPC.GetTokenAccountBalance(ctx, depATA, s.client.Commitment)
		if err != nil || balRes == nil || balRes.Value == nil {
			return "", fmt.Errorf("get token balance: %w", err)
		}
		if _, err := fmt.Sscanf(balRes.Value.Amount, "%d", &amount); err != nil || amount == 0 {
			return "", fmt.Errorf("zero token balance")
		}
	}

	tx, err := s.jupiter.BuildSwapToUSDC(ctx, tok.MintAddress, amount, s.opts.SlippageBP, depositKey.PublicKey(), treasuryUSDCATA)
	if err != nil {
		return "", err
	}
	_, err = tx.Sign(func(pub sol.PublicKey) *sol.PrivateKey {
		if pub.Equals(depositKey.PublicKey()) {
			return &depositKey
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sig, err := s.client.RPC.SendTransaction(ctx, tx)
	if err != nil {
		return "", fmt.Errorf("send jupiter swap tx: %w", err)
	}
	return sig.String(), nil
}

func (s *Sweeper) sweepSOL(ctx context.Context, depositKey sol.PrivateKey, treasury sol.PublicKey) (string, error) {
	balRes, err := s.client.RPC.GetBalance(ctx, depositKey.PublicKey(), s.client.Commitment)
	if err != nil {
		return "", fmt.Errorf("get balance: %w", err)
	}
	if balRes.Value <= solTransferFeeLamports {
		return "", fmt.Errorf("balance %d lamports too small to cover fee", balRes.Value)
	}
	sendAmount := balRes.Value - solTransferFeeLamports

	bh, err := s.client.RPC.GetLatestBlockhash(ctx, s.client.Commitment)
	if err != nil {
		return "", fmt.Errorf("get blockhash: %w", err)
	}

	ix := system.NewTransferInstruction(sendAmount, depositKey.PublicKey(), treasury).Build()
	tx, err := sol.NewTransaction([]sol.Instruction{ix}, bh.Value.Blockhash, sol.TransactionPayer(depositKey.PublicKey()))
	if err != nil {
		return "", err
	}
	_, err = tx.Sign(func(pub sol.PublicKey) *sol.PrivateKey {
		if pub.Equals(depositKey.PublicKey()) {
			return &depositKey
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	sig, err := s.client.RPC.SendTransaction(ctx, tx)
	if err != nil {
		return "", fmt.Errorf("send sol sweep tx: %w", err)
	}
	return sig.String(), nil
}

// sweepSPL supports both classic SPL Token and Token-2022 (Token Extensions).
func (s *Sweeper) sweepSPL(ctx context.Context, depositKey, feePayer sol.PrivateKey, treasury, mint, tokenProg sol.PublicKey, decimals uint8) (string, error) {
	depositATA, err := FindATAForProgram(depositKey.PublicKey(), mint, tokenProg)
	if err != nil {
		return "", err
	}
	treasuryATA, err := FindATAForProgram(treasury, mint, tokenProg)
	if err != nil {
		return "", err
	}

	balRes, err := s.client.RPC.GetTokenAccountBalance(ctx, depositATA, s.client.Commitment)
	if err != nil {
		return "", fmt.Errorf("get token balance: %w", err)
	}
	if balRes == nil || balRes.Value == nil || balRes.Value.Amount == "0" {
		return "", fmt.Errorf("deposit ATA %s has zero token balance", depositATA)
	}

	var amount uint64
	if _, err := fmt.Sscanf(balRes.Value.Amount, "%d", &amount); err != nil || amount == 0 {
		return "", fmt.Errorf("invalid token balance %q", balRes.Value.Amount)
	}

	var instructions []sol.Instruction
	// CreateIdempotent ATA instruction (works for both SPL and Token-2022)
	if _, err := s.client.RPC.GetAccountInfo(ctx, treasuryATA); err != nil {
		instructions = append(instructions, sol.NewInstruction(
			sol.SPLAssociatedTokenAccountProgramID,
			sol.AccountMetaSlice{
				sol.Meta(feePayer.PublicKey()).WRITE().SIGNER(),
				sol.Meta(treasuryATA).WRITE(),
				sol.Meta(treasury),
				sol.Meta(mint),
				sol.Meta(sol.SystemProgramID),
				sol.Meta(tokenProg),
			},
			[]byte{1}, // CreateIdempotent
		))
	}

	// TransferChecked (index = 12, u64 amount LE, u8 decimals) targeting tokenProg
	transferData := make([]byte, 10)
	transferData[0] = 12
	binary.LittleEndian.PutUint64(transferData[1:9], amount)
	transferData[9] = decimals
	instructions = append(instructions, sol.NewInstruction(
		tokenProg,
		sol.AccountMetaSlice{
			sol.Meta(depositATA).WRITE(),
			sol.Meta(mint),
			sol.Meta(treasuryATA).WRITE(),
			sol.Meta(depositKey.PublicKey()).SIGNER(),
		},
		transferData,
	))

	// CloseAccount (index = 9) on deposit ATA to reclaim rent back to feePayer
	instructions = append(instructions, sol.NewInstruction(
		tokenProg,
		sol.AccountMetaSlice{
			sol.Meta(depositATA).WRITE(),
			sol.Meta(feePayer.PublicKey()).WRITE(),
			sol.Meta(depositKey.PublicKey()).SIGNER(),
		},
		[]byte{9},
	))

	bh, err := s.client.RPC.GetLatestBlockhash(ctx, s.client.Commitment)
	if err != nil {
		return "", fmt.Errorf("get blockhash: %w", err)
	}

	tx, err := sol.NewTransaction(instructions, bh.Value.Blockhash, sol.TransactionPayer(feePayer.PublicKey()))
	if err != nil {
		return "", err
	}
	_, err = tx.Sign(func(pub sol.PublicKey) *sol.PrivateKey {
		if pub.Equals(feePayer.PublicKey()) {
			return &feePayer
		}
		if pub.Equals(depositKey.PublicKey()) {
			return &depositKey
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	sig, err := s.client.RPC.SendTransaction(ctx, tx)
	if err != nil {
		return "", fmt.Errorf("send spl sweep tx: %w", err)
	}
	return sig.String(), nil
}
