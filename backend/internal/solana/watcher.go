package solana

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"strings"
	"time"

	sol "github.com/gagliardetto/solana-go"
	"github.com/google/uuid"
	"github.com/paymentgateway/solana-gateway/internal/db"
)

type EventSink interface {
	EmitWebhook(eventType string, data any)
	PublishInvoiceUpdate(invoiceID string, payload any)
}

type Watcher struct {
	store       *db.Store
	client      *Client
	sink        EventSink
	interval    time.Duration
	toleranceBP int
	logger      *slog.Logger
	backoffTill time.Time
}

func NewWatcher(store *db.Store, client *Client, sink EventSink, interval time.Duration, toleranceBP int, logger *slog.Logger) *Watcher {
	return &Watcher{
		store:       store,
		client:      client,
		sink:        sink,
		interval:    interval,
		toleranceBP: toleranceBP,
		logger:      logger,
	}
}

// EvaluatePaymentStatus determines whether received atomic units satisfy expected
// taking underpayment tolerance (in basis points, e.g. 50 = 0.5%) into account.
func EvaluatePaymentStatus(expected, received int64, toleranceBP int) string {
	if received > expected {
		return db.InvoiceStatusOverpaid
	}
	minAccepted := expected
	if toleranceBP > 0 {
		minAccepted = expected - (expected*int64(toleranceBP))/10000
	}
	if received >= minAccepted {
		return db.InvoiceStatusPaid
	}
	return db.InvoiceStatusUnderpaid
}

func (w *Watcher) Run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	w.logger.Info("solana chain watcher started", "interval", w.interval.String())
	// Run an immediate poll on startup so any pending payments are picked up right away
	w.poll(ctx)

	for {
		select {
		case <-ctx.Done():
			w.logger.Info("solana chain watcher stopped")
			return
		case <-ticker.C:
			w.poll(ctx)
		}
	}
}

// VerifySignature immediately inspects a specific transaction signature against an invoice.
func (w *Watcher) VerifySignature(ctx context.Context, inv *db.Invoice, sigStr string) (bool, error) {
	sig, err := sol.SignatureFromBase58(strings.TrimSpace(sigStr))
	if err != nil {
		return false, fmt.Errorf("invalid transaction signature: %w", err)
	}
	exists, err := w.store.PaymentExists(sig.String())
	if err != nil {
		return false, err
	}
	if exists {
		return true, nil
	}

	// Try matching against treasury (reference mode) first, then deposit address
	candidates := []struct {
		owner  string
		method string
	}{
		{owner: inv.RecipientAddress, method: "reference"},
	}
	if inv.DepositAddress != nil && *inv.DepositAddress != "" {
		candidates = append(candidates, struct {
			owner  string
			method string
		}{owner: *inv.DepositAddress, method: "deposit_address"})
	}

	for _, c := range candidates {
		transfer, err := w.client.InspectTransaction(ctx, sig, c.owner, inv.Token)
		if err != nil || transfer == nil || transfer.Amount <= 0 {
			continue
		}
		if err := w.recordTransfer(inv, transfer, c.method); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func (w *Watcher) poll(ctx context.Context) {
	invoices, err := w.store.ListWatchableInvoices()
	if err != nil {
		w.logger.Error("watcher list invoices failed", "err", err)
		return
	}
	if len(invoices) == 0 {
		return
	}
	now := time.Now().UTC()

	// 1. Handle expirations first
	var active []*db.Invoice
	for i := range invoices {
		inv := &invoices[i]
		if inv.Token == nil {
			continue
		}
		if now.After(inv.ExpiresAt) && inv.Status == db.InvoiceStatusPending {
			if err := w.store.UpdateInvoiceStatus(inv.ID, db.InvoiceStatusExpired, inv.AmountReceived, nil); err != nil {
				w.logger.Error("expire invoice failed", "invoice_id", inv.ID, "err", err)
				continue
			}
			inv.Status = db.InvoiceStatusExpired
			w.sink.PublishInvoiceUpdate(inv.ID, map[string]any{
				"event":   "invoice.expired",
				"invoice": inv,
			})
			w.sink.EmitWebhook("invoice.expired", inv)
			continue
		}
		active = append(active, inv)
	}
	if len(active) == 0 {
		return
	}

	// 2. Batch-check all unique deposit addresses in ONE getMultipleAccounts RPC call
	w.checkDepositAddressesBatched(ctx, active)

	// 3. Poll Solana Pay reference pubkeys (with rate-limit backoff awareness)
	if time.Now().Before(w.backoffTill) {
		return
	}
	for _, inv := range active {
		if inv.Status == db.InvoiceStatusPaid || inv.Status == db.InvoiceStatusOverpaid {
			continue
		}
		if inv.ReferencePubkey != nil && *inv.ReferencePubkey != "" &&
			(inv.PaymentMode == db.PaymentModeReference || inv.PaymentMode == db.PaymentModeHybrid) {
			if rateLimited := w.checkAddressBySignatures(ctx, inv, *inv.ReferencePubkey, inv.RecipientAddress, "reference"); rateLimited {
				w.backoffTill = time.Now().Add(15 * time.Second)
				w.logger.Warn("solana rpc rate-limited on getSignaturesForAddress; backing off 15s")
				return
			}
			time.Sleep(350 * time.Millisecond)
		}
	}
}

func (w *Watcher) checkDepositAddressesBatched(ctx context.Context, invoices []*db.Invoice) {
	type target struct {
		inv       *db.Invoice
		watchPub  sol.PublicKey
		isNative  bool
	}
	var targets []target
	var pubkeys []sol.PublicKey

	for _, inv := range invoices {
		if inv.DepositAddress == nil || *inv.DepositAddress == "" {
			continue
		}
		if inv.PaymentMode != db.PaymentModeDepositAddress && inv.PaymentMode != db.PaymentModeHybrid {
			continue
		}
		ownerPub, err := sol.PublicKeyFromBase58(*inv.DepositAddress)
		if err != nil {
			continue
		}
		if inv.Token.MintAddress == db.NativeSOLMint {
			targets = append(targets, target{inv: inv, watchPub: ownerPub, isNative: true})
			pubkeys = append(pubkeys, ownerPub)
		} else {
			mintPub, err := sol.PublicKeyFromBase58(inv.Token.MintAddress)
			if err != nil {
				continue
			}
			ata, err := FindATAForProgram(ownerPub, mintPub, TokenProgramPubkey(inv.Token.TokenProgram))
			if err != nil {
				continue
			}
			targets = append(targets, target{inv: inv, watchPub: ata, isNative: false})
			pubkeys = append(pubkeys, ata)
		}
	}
	if len(pubkeys) == 0 {
		return
	}

	batchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	accounts, err := w.client.GetMultipleAccounts(batchCtx, pubkeys)
	if err != nil {
		w.logger.Warn("batched deposit account check failed", "err", err)
		return
	}

	for i, acc := range accounts {
		if acc == nil || i >= len(targets) {
			continue
		}
		t := targets[i]
		var onChainBal int64
		if t.isNative {
			onChainBal = int64(acc.Lamports)
		} else {
			// SPL Token account layout: amount is a little-endian uint64 at byte offset 64..72
			data := acc.Data.GetBinary()
			if len(data) >= 72 {
				onChainBal = int64(binary.LittleEndian.Uint64(data[64:72]))
			}
		}
		if onChainBal <= t.inv.AmountReceived {
			continue
		}

		// Funds confirmed on-chain at this unique deposit address!
		// Try fetching exact tx signature first; if RPC rate-limits getSignaturesForAddress,
		// still credit the verified on-chain balance delta so the customer isn't stuck waiting.
		recorded := false
		if time.Now().After(w.backoffTill) {
			rateLimited := w.checkAddressBySignatures(ctx, t.inv, t.watchPub.String(), *t.inv.DepositAddress, "deposit_address")
			if rateLimited {
				w.backoffTill = time.Now().Add(15 * time.Second)
			} else if t.inv.AmountReceived >= onChainBal {
				recorded = true
			}
		}

		if !recorded && onChainBal > t.inv.AmountReceived {
			delta := onChainBal - t.inv.AmountReceived
			syntheticSig := fmt.Sprintf("balance_%s_%d", t.inv.ID, onChainBal)
			if exists, _ := w.store.PaymentExists(syntheticSig); !exists {
				transfer := &IncomingTransfer{
					Signature:   syntheticSig,
					Sender:      "onchain_deposit",
					Destination: *t.inv.DepositAddress,
					Amount:      delta,
				}
				if err := w.recordTransfer(t.inv, transfer, "deposit_address"); err != nil {
					w.logger.Error("record balance deposit failed", "invoice_id", t.inv.ID, "err", err)
				}
			}
		}
	}
}

func (w *Watcher) checkAddressBySignatures(ctx context.Context, inv *db.Invoice, watchAddr, creditOwner, method string) (rateLimited bool) {
	pollCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	sigs, err := w.client.GetRecentSignatures(pollCtx, watchAddr, 10)
	if err != nil {
		if strings.Contains(err.Error(), "429") || strings.Contains(strings.ToLower(err.Error()), "too many requests") {
			return true
		}
		w.logger.Warn("getSignaturesForAddress failed", "addr", watchAddr, "err", err)
		return false
	}

	for _, sigInfo := range sigs {
		if sigInfo == nil || sigInfo.Err != nil {
			continue
		}
		sigStr := sigInfo.Signature.String()
		exists, err := w.store.PaymentExists(sigStr)
		if err != nil || exists {
			continue
		}

		transfer, err := w.client.InspectTransaction(pollCtx, sigInfo.Signature, creditOwner, inv.Token)
		if err != nil {
			if strings.Contains(err.Error(), "429") {
				return true
			}
			continue
		}
		if transfer == nil || transfer.Amount <= 0 {
			continue
		}
		if err := w.recordTransfer(inv, transfer, method); err != nil {
			w.logger.Error("record payment failed", "invoice_id", inv.ID, "sig", sigStr, "err", err)
		}
	}
	return false
}

func (w *Watcher) recordTransfer(inv *db.Invoice, transfer *IncomingTransfer, method string) error {
	now := time.Now().UTC()
	payment := &db.Payment{
		ID:                 "pay_" + uuid.NewString()[:12],
		InvoiceID:          inv.ID,
		TxSignature:        transfer.Signature,
		SenderAddress:      transfer.Sender,
		DestinationAddress: transfer.Destination,
		TokenID:            inv.TokenID,
		AmountAtomic:       transfer.Amount,
		Slot:               transfer.Slot,
		Commitment:         string(w.client.Commitment),
		DetectionMethod:    method,
		DetectedAt:         now,
	}
	if err := w.store.CreatePayment(payment); err != nil {
		return err
	}

	inv.AmountReceived += transfer.Amount
	inv.Payments = append(inv.Payments, *payment)

	newStatus := EvaluatePaymentStatus(inv.AmountExpected, inv.AmountReceived, w.toleranceBP)
	var paidAt *time.Time
	if newStatus == db.InvoiceStatusPaid || newStatus == db.InvoiceStatusOverpaid {
		paidAt = &now
	}

	if err := w.store.UpdateInvoiceStatus(inv.ID, newStatus, inv.AmountReceived, paidAt); err != nil {
		return err
	}
	inv.Status = newStatus
	if paidAt != nil {
		inv.PaidAt = paidAt
	}

	w.logger.Info("payment detected",
		"invoice_id", inv.ID,
		"method", method,
		"amount", transfer.Amount,
		"status", newStatus,
		"tx", transfer.Signature,
	)

	if method == "deposit_address" && inv.DepositAddress != nil {
		job := &db.SweepJob{
			ID:             "swp_" + uuid.NewString()[:12],
			InvoiceID:      inv.ID,
			DepositAddress: *inv.DepositAddress,
			TokenID:        inv.TokenID,
			AmountAtomic:   transfer.Amount,
			Status:         db.SweepStatusPending,
			NextAttemptAt:  now,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if err := w.store.CreateSweepJob(job); err != nil {
			w.logger.Error("enqueue sweep job failed", "invoice_id", inv.ID, "err", err)
		}
	}

	w.sink.PublishInvoiceUpdate(inv.ID, map[string]any{
		"event":   "invoice." + newStatus,
		"invoice": inv,
		"payment": payment,
	})
	w.sink.EmitWebhook("invoice.payment_detected", map[string]any{
		"invoice": inv,
		"payment": payment,
	})
	switch newStatus {
	case db.InvoiceStatusPaid:
		w.sink.EmitWebhook("invoice.paid", inv)
	case db.InvoiceStatusOverpaid:
		w.sink.EmitWebhook("invoice.paid", inv)
		w.sink.EmitWebhook("invoice.overpaid", inv)
	case db.InvoiceStatusUnderpaid:
		w.sink.EmitWebhook("invoice.underpaid", inv)
	}
	return nil
}
