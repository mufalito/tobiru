// Lightweight browser wallet helper supporting Phantom & Solflare.
// Uses @solana/web3.js loaded on the checkout page to construct SOL/SPL transfers
// with the Solana Pay `reference` account attached.
import { Buffer } from "https://cdn.jsdelivr.net/npm/buffer@6.0.3/+esm";

if (!window.Buffer) {
  window.Buffer = Buffer;
}

export function detectWalletProvider() {
  if (window.phantom?.solana?.isPhantom) return { name: "Phantom", provider: window.phantom.solana };
  if (window.solana?.isPhantom) return { name: "Phantom", provider: window.solana };
  if (window.solflare?.isSolflare) return { name: "Solflare", provider: window.solflare };
  if (window.solana) return { name: "Solana Wallet", provider: window.solana };
  return null;
}

export async function payInvoiceWithWallet(invoice, network) {
  const detected = detectWalletProvider();
  if (!detected) {
    throw new Error("No Solana browser wallet detected (install Phantom or Solflare, or scan the QR code).");
  }
  const web3 = window.solanaWeb3;
  if (!web3) {
    throw new Error("Solana Web3 library not loaded. Please scan the QR code or use the manual deposit address.");
  }

  const { provider } = detected;
  const resp = await provider.connect();
  const payerPubkey = resp?.publicKey || provider.publicKey;
  if (!payerPubkey) throw new Error("Wallet connection rejected.");

  const rpcUrl = network === "mainnet"
    ? "https://api.mainnet-beta.solana.com"
    : "https://api.devnet.solana.com";
  const connection = new web3.Connection(rpcUrl, "confirmed");

  const recipient = new web3.PublicKey(invoice.recipient_address);
  const reference = invoice.reference_pubkey ? new web3.PublicKey(invoice.reference_pubkey) : null;
  const tx = new web3.Transaction();

  if (invoice.token.mint_address === "SOL") {
    const ix = web3.SystemProgram.transfer({
      fromPubkey: payerPubkey,
      toPubkey: recipient,
      lamports: Number(invoice.amount_expected),
    });
    if (reference) {
      ix.keys.push({ pubkey: reference, isSigner: false, isWritable: false });
    }
    tx.add(ix);
  } else {
    // SPL Token or Token-2022 TransferChecked instruction
    const tokenProgStr = invoice.token.token_program === "token_2022"
      ? "TokenzQdBNbLqP5VEhdkAS6EPFLC1PHnBqCXEpPxuEb"
      : "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA";
    const TOKEN_PROGRAM_ID = new web3.PublicKey(tokenProgStr);
    const ATA_PROGRAM_ID = new web3.PublicKey("ATokenGPvbdGVxr1b2hvZbsiqW5xWH25efTNsLJA8knL");
    const mint = new web3.PublicKey(invoice.token.mint_address);

    const [senderATA] = web3.PublicKey.findProgramAddressSync(
      [payerPubkey.toBytes(), TOKEN_PROGRAM_ID.toBytes(), mint.toBytes()],
      ATA_PROGRAM_ID
    );
    const [recipientATA] = web3.PublicKey.findProgramAddressSync(
      [recipient.toBytes(), TOKEN_PROGRAM_ID.toBytes(), mint.toBytes()],
      ATA_PROGRAM_ID
    );

    // Ensure recipient ATA exists; if not, include CreateAssociatedTokenAccount instruction
    const recipInfo = await connection.getAccountInfo(recipientATA);
    if (!recipInfo) {
      tx.add(new web3.TransactionInstruction({
        programId: ATA_PROGRAM_ID,
        keys: [
          { pubkey: payerPubkey, isSigner: true, isWritable: true },
          { pubkey: recipientATA, isSigner: false, isWritable: true },
          { pubkey: recipient, isSigner: false, isWritable: false },
          { pubkey: mint, isSigner: false, isWritable: false },
          { pubkey: web3.SystemProgram.programId, isSigner: false, isWritable: false },
          { pubkey: TOKEN_PROGRAM_ID, isSigner: false, isWritable: false },
        ],
        data: new Uint8Array(0),
      }));
    }

    // SPL Token TransferChecked (instruction index = 12, u64 little-endian amount, u8 decimals)
    const data = new Uint8Array(10);
    data[0] = 12;
    const view = new DataView(data.buffer);
    view.setBigUint64(1, BigInt(invoice.amount_expected), true);
    data[9] = Number(invoice.token.decimals);

    const keys = [
      { pubkey: senderATA, isSigner: false, isWritable: true },
      { pubkey: mint, isSigner: false, isWritable: false },
      { pubkey: recipientATA, isSigner: false, isWritable: true },
      { pubkey: payerPubkey, isSigner: true, isWritable: false },
    ];
    if (reference) {
      keys.push({ pubkey: reference, isSigner: false, isWritable: false });
    }
    tx.add(new web3.TransactionInstruction({ programId: TOKEN_PROGRAM_ID, keys, data }));
  }

  const { blockhash } = await connection.getLatestBlockhash("confirmed");
  tx.recentBlockhash = blockhash;
  tx.feePayer = payerPubkey;

  const { signature } = await provider.signAndSendTransaction(tx);
  return signature;
}
