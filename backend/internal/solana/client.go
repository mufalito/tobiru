package solana

import (
	"context"
	"fmt"
	"strconv"

	sol "github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/rpc"
	"github.com/paymentgateway/solana-gateway/internal/db"
)

var (
	TokenProgramID     = sol.TokenProgramID
	Token2022ProgramID = sol.MustPublicKeyFromBase58("TokenzQdBNbLqP5VEhdkAS6EPFLC1PHnBqCXEpPxuEb")
)

type Client struct {
	RPC        *rpc.Client
	Commitment rpc.CommitmentType
}

func NewClient(rpcURL, commitment string) *Client {
	c := rpc.CommitmentConfirmed
	if commitment == "finalized" {
		c = rpc.CommitmentFinalized
	}
	return &Client{
		RPC:        rpc.New(rpcURL),
		Commitment: c,
	}
}

// GenerateKeypair returns a new Ed25519 Solana keypair.
func GenerateKeypair() *sol.Wallet {
	return sol.NewWallet()
}

// TokenProgramPubkey returns the Solana program ID for "spl" or "token_2022".
func TokenProgramPubkey(program string) sol.PublicKey {
	if program == db.TokenProgramToken22 {
		return Token2022ProgramID
	}
	return TokenProgramID
}

// FindATA derives the classic SPL Associated Token Account for (owner, mint).
func FindATA(owner, mint sol.PublicKey) (sol.PublicKey, error) {
	return FindATAForProgram(owner, mint, TokenProgramID)
}

// FindATAForProgram derives the Associated Token Account for either classic SPL or Token-2022.
func FindATAForProgram(owner, mint, tokenProgram sol.PublicKey) (sol.PublicKey, error) {
	ata, _, err := sol.FindProgramAddress(
		[][]byte{owner[:], tokenProgram[:], mint[:]},
		sol.SPLAssociatedTokenAccountProgramID,
	)
	return ata, err
}

// GetMintInfo queries the RPC to auto-discover both decimals and whether the mint uses SPL or Token-2022.
func (c *Client) GetMintInfo(ctx context.Context, mintAddr string) (decimals int, tokenProgram string, err error) {
	mintPub, err := sol.PublicKeyFromBase58(mintAddr)
	if err != nil {
		return 0, "", fmt.Errorf("invalid mint address: %w", err)
	}
	tokenProgram = db.TokenProgramSPL
	if accInfo, aErr := c.RPC.GetAccountInfo(ctx, mintPub); aErr == nil && accInfo != nil && accInfo.Value != nil {
		if accInfo.Value.Owner.Equals(Token2022ProgramID) {
			tokenProgram = db.TokenProgramToken22
		}
	}
	supply, err := c.RPC.GetTokenSupply(ctx, mintPub, c.Commitment)
	if err != nil {
		return 0, tokenProgram, fmt.Errorf("rpc getTokenSupply: %w", err)
	}
	if supply == nil || supply.Value == nil {
		return 0, tokenProgram, fmt.Errorf("mint %s not found", mintAddr)
	}
	return int(supply.Value.Decimals), tokenProgram, nil
}

// GetMintDecimals queries the Solana RPC for an SPL token mint's decimals.
func (c *Client) GetMintDecimals(ctx context.Context, mintAddr string) (int, error) {
	d, _, err := c.GetMintInfo(ctx, mintAddr)
	return d, err
}

// GetMultipleAccounts fetches up to 100 accounts in a single batched RPC call.
func (c *Client) GetMultipleAccounts(ctx context.Context, addrs []sol.PublicKey) ([]*rpc.Account, error) {
	if len(addrs) == 0 {
		return nil, nil
	}
	res, err := c.RPC.GetMultipleAccountsWithOpts(ctx, addrs, &rpc.GetMultipleAccountsOpts{
		Encoding:   sol.EncodingBase64,
		Commitment: c.Commitment,
	})
	if err != nil {
		return nil, err
	}
	if res == nil {
		return nil, nil
	}
	return res.Value, nil
}

// GetRecentSignatures fetches recent transaction signatures touching an address.
func (c *Client) GetRecentSignatures(ctx context.Context, addr string, limit int) ([]*rpc.TransactionSignature, error) {
	pub, err := sol.PublicKeyFromBase58(addr)
	if err != nil {
		return nil, err
	}
	opts := &rpc.GetSignaturesForAddressOpts{
		Limit:      &limit,
		Commitment: c.Commitment,
	}
	return c.RPC.GetSignaturesForAddressWithOpts(ctx, pub, opts)
}

// IncomingTransfer represents a verified net credit to a destination address in a confirmed tx.
type IncomingTransfer struct {
	Signature   string
	Sender      string
	Destination string
	Amount      int64
	Slot        uint64
}

// InspectTransaction fetches a transaction and extracts the net incoming amount of `tok`
// credited to `destinationOwner` (the wallet pubkey, NOT the ATA).
func (c *Client) InspectTransaction(ctx context.Context, sig sol.Signature, destinationOwner string, tok *db.Token) (*IncomingTransfer, error) {
	maxVer := uint64(0)
	txRes, err := c.RPC.GetTransaction(ctx, sig, &rpc.GetTransactionOpts{
		Encoding:                       sol.EncodingBase64,
		Commitment:                     c.Commitment,
		MaxSupportedTransactionVersion: &maxVer,
	})
	if err != nil {
		return nil, err
	}
	if txRes == nil || txRes.Meta == nil || txRes.Meta.Err != nil {
		return nil, nil
	}
	tx, err := txRes.Transaction.GetTransaction()
	if err != nil {
		return nil, err
	}

	keys := make([]string, len(tx.Message.AccountKeys))
	for i, k := range tx.Message.AccountKeys {
		keys[i] = k.String()
	}
	if txRes.Meta.LoadedAddresses.Writable != nil {
		for _, k := range txRes.Meta.LoadedAddresses.Writable {
			keys = append(keys, k.String())
		}
	}
	if txRes.Meta.LoadedAddresses.ReadOnly != nil {
		for _, k := range txRes.Meta.LoadedAddresses.ReadOnly {
			keys = append(keys, k.String())
		}
	}

	var delta int64
	if tok.MintAddress == db.NativeSOLMint {
		delta = ComputeSOLDelta(keys, txRes.Meta.PreBalances, txRes.Meta.PostBalances, destinationOwner)
	} else {
		delta = ComputeSPLDelta(txRes.Meta.PreTokenBalances, txRes.Meta.PostTokenBalances, destinationOwner, tok.MintAddress)
	}
	if delta <= 0 {
		return nil, nil
	}

	sender := ""
	if len(keys) > 0 {
		sender = keys[0]
	}
	return &IncomingTransfer{
		Signature:   sig.String(),
		Sender:      sender,
		Destination: destinationOwner,
		Amount:      delta,
		Slot:        txRes.Slot,
	}, nil
}

// ComputeSOLDelta computes net lamports received by destinationOwner in a transaction.
func ComputeSOLDelta(accountKeys []string, preBalances, postBalances []uint64, destinationOwner string) int64 {
	for i, k := range accountKeys {
		if k == destinationOwner && i < len(preBalances) && i < len(postBalances) {
			if postBalances[i] > preBalances[i] {
				return int64(postBalances[i] - preBalances[i])
			}
			return 0
		}
	}
	return 0
}

// ComputeSPLDelta computes net SPL token atomic units received by destinationOwner for mintAddr.
func ComputeSPLDelta(preTokens, postTokens []rpc.TokenBalance, destinationOwner, mintAddr string) int64 {
	preMap := map[uint16]int64{}
	for _, tb := range preTokens {
		if tb.Owner != nil && tb.Owner.String() == destinationOwner && tb.Mint.String() == mintAddr && tb.UiTokenAmount != nil {
			if v, err := strconv.ParseInt(tb.UiTokenAmount.Amount, 10, 64); err == nil {
				preMap[tb.AccountIndex] = v
			}
		}
	}
	var totalDelta int64
	for _, tb := range postTokens {
		if tb.Owner != nil && tb.Owner.String() == destinationOwner && tb.Mint.String() == mintAddr && tb.UiTokenAmount != nil {
			if postVal, err := strconv.ParseInt(tb.UiTokenAmount.Amount, 10, 64); err == nil {
				preVal := preMap[tb.AccountIndex]
				if postVal > preVal {
					totalDelta += postVal - preVal
				}
			}
		}
	}
	return totalDelta
}
