package solana

import (
	"strings"
	"testing"

	sol "github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/rpc"
	"github.com/paymentgateway/solana-gateway/internal/db"
)

func TestFormatAndParseAtomic(t *testing.T) {
	if got := FormatAtomic(25_000_000, 6); got != "25" {
		t.Fatalf("expected 25, got %q", got)
	}
	if got := FormatAtomic(1_500_000, 6); got != "1.5" {
		t.Fatalf("expected 1.5, got %q", got)
	}
	if got := FormatAtomic(100_000_000, 9); got != "0.1" {
		t.Fatalf("expected 0.1, got %q", got)
	}

	v, err := ParseDecimalToAtomic("12.345", 6)
	if err != nil || v != 12_345_000 {
		t.Fatalf("expected 12345000, got %d (err=%v)", v, err)
	}
	if _, err := ParseDecimalToAtomic("1.1234567", 6); err == nil {
		t.Fatal("expected precision overflow error")
	}
}

func TestBuildSolanaPayURL(t *testing.T) {
	usdc := &db.Token{Symbol: "USDC", MintAddress: "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v", Decimals: 6}
	u := BuildSolanaPayURL("TreasuryPubkey", 25_500_000, usdc, "RefPubkey", "Demo Store", "Order #1", "inv_1")
	if !strings.HasPrefix(u, "solana:TreasuryPubkey?") {
		t.Fatalf("unexpected prefix: %s", u)
	}
	for _, want := range []string{"amount=25.5", "spl-token=EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v", "reference=RefPubkey", "memo=inv_1"} {
		if !strings.Contains(u, want) {
			t.Fatalf("expected %q in %q", want, u)
		}
	}

	solTok := &db.Token{Symbol: "SOL", MintAddress: db.NativeSOLMint, Decimals: 9}
	su := BuildSolanaPayURL("TreasuryPubkey", 500_000_000, solTok, "RefPubkey", "", "", "")
	if strings.Contains(su, "spl-token=") {
		t.Fatalf("SOL URL should not contain spl-token: %s", su)
	}
	if !strings.Contains(su, "amount=0.5") {
		t.Fatalf("expected amount=0.5 in %s", su)
	}
}

func TestComputeSOLAndSPLDelta(t *testing.T) {
	keys := []string{"Sender1", "Treasury1"}
	pre := []uint64{2_000_000_000, 100_000_000}
	post := []uint64{1_499_995_000, 600_000_000}
	if d := ComputeSOLDelta(keys, pre, post, "Treasury1"); d != 500_000_000 {
		t.Fatalf("expected 500000000 lamports, got %d", d)
	}
	if d := ComputeSOLDelta(keys, pre, post, "Sender1"); d != 0 {
		t.Fatalf("expected 0 for sender, got %d", d)
	}

	owner := sol.NewWallet().PublicKey()
	mint := sol.NewWallet().PublicKey()
	preTok := []rpc.TokenBalance{
		{AccountIndex: 2, Mint: mint, Owner: &owner, UiTokenAmount: &rpc.UiTokenAmount{Amount: "1000000"}},
	}
	postTok := []rpc.TokenBalance{
		{AccountIndex: 2, Mint: mint, Owner: &owner, UiTokenAmount: &rpc.UiTokenAmount{Amount: "26000000"}},
	}
	if d := ComputeSPLDelta(preTok, postTok, owner.String(), mint.String()); d != 25_000_000 {
		t.Fatalf("expected 25000000, got %d", d)
	}
}

func TestUnderpaymentToleranceAndToken2022ATA(t *testing.T) {
	// 50 bps = 0.5% tolerance on 10,000 -> min accepted = 9,950
	if st := EvaluatePaymentStatus(10_000, 9_950, 50); st != db.InvoiceStatusPaid {
		t.Fatalf("expected paid within 0.5%% tolerance, got %s", st)
	}
	if st := EvaluatePaymentStatus(10_000, 9_949, 50); st != db.InvoiceStatusUnderpaid {
		t.Fatalf("expected underpaid below tolerance, got %s", st)
	}
	if st := EvaluatePaymentStatus(10_000, 10_001, 50); st != db.InvoiceStatusOverpaid {
		t.Fatalf("expected overpaid, got %s", st)
	}

	// Token-2022 ATA must differ from classic SPL ATA for the same (owner, mint)
	owner := sol.NewWallet().PublicKey()
	mint := sol.NewWallet().PublicKey()
	splATA, err := FindATAForProgram(owner, mint, TokenProgramID)
	if err != nil {
		t.Fatal(err)
	}
	t22ATA, err := FindATAForProgram(owner, mint, Token2022ProgramID)
	if err != nil {
		t.Fatal(err)
	}
	if splATA.Equals(t22ATA) {
		t.Fatal("expected distinct ATAs for SPL vs Token-2022")
	}
}
