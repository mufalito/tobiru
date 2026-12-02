import { API_BASE, apiFetch, copyText, escapeHTML, explorerTxURL, formatAtomic } from "/shared/api.js";
import { detectWalletProvider, payInvoiceWithWallet } from "/shared/solana-wallet.js";

const root = document.getElementById("checkout-root");
const netBadge = document.getElementById("network-badge");

let sseSource = null;
let timerHandle = null;
let currentTab = "qr";

function init() {
  const parts = window.location.pathname.split("/").filter(Boolean);
  if (parts[0] === "pay" && parts[1]) {
    loadPaymentLink(parts[1]);
  } else if (parts[0] === "checkout" && parts[1]) {
    loadInvoice(parts[1]);
  } else {
    root.innerHTML = `<div class="alert alert-error">Missing checkout invoice ID or payment link slug.</div>`;
  }
}

function applyBranding(branding) {
  if (!branding) return;
  if (branding.store_name) {
    const titleEl = document.getElementById("brand-title");
    if (titleEl) titleEl.textContent = branding.store_name;
    document.title = `${branding.store_name} — Checkout`;
  }
  if (branding.brand_color && /^#[0-9a-fA-F]{6}$/.test(branding.brand_color)) {
    document.documentElement.style.setProperty("--primary", branding.brand_color);
    document.documentElement.style.setProperty("--accent", branding.brand_color);
  }
  const logoEl = document.getElementById("brand-logo");
  if (logoEl && branding.logo_url) {
    logoEl.style.background = "transparent";
    logoEl.style.boxShadow = "none";
    logoEl.innerHTML = `<img src="${escapeHTML(branding.logo_url)}" alt="logo" style="width:30px;height:30px;border-radius:8px;object-fit:cover;" />`;
  }
  const footerEl = document.getElementById("checkout-footer");
  if (footerEl && branding.support_email) {
    footerEl.innerHTML = `Need help? <a href="mailto:${escapeHTML(branding.support_email)}">${escapeHTML(branding.support_email)}</a> &middot; Instant On-Chain Settlement`;
  }
}

function buildReturnURL(rawURL, inv) {
  try {
    const u = new URL(rawURL, window.location.origin);
    u.searchParams.set("invoice_id", inv.id);
    u.searchParams.set("status", inv.status);
    return u.toString();
  } catch {
    return rawURL;
  }
}

async function loadPaymentLink(slug) {
  try {
    const data = await apiFetch(`/v1/pay/${encodeURIComponent(slug)}`, { auth: false });
    netBadge.textContent = data.network || "devnet";
    applyBranding(data.branding);
    renderPaymentLinkForm(data.payment_link, data.tokens || []);
  } catch (err) {
    root.innerHTML = `<div class="alert alert-error">${escapeHTML(err.message)}</div>`;
  }
}

function renderPaymentLinkForm(pl, tokens) {
  const tokenOpts = tokens.map((t) => `<option value="${escapeHTML(t.id)}">${escapeHTML(t.symbol)} — ${escapeHTML(t.name)}</option>`).join("");
  let amountHTML = "";
  if (pl.amount_mode === "fixed_usd") {
    amountHTML = `<div class="alert alert-info">Amount: <strong>$${Number(pl.fiat_amount_usd).toFixed(2)} USD</strong> (converted live at checkout)</div>`;
  } else if (pl.amount_mode === "fixed_token") {
    const primary = tokens[0];
    const disp = primary ? `${formatAtomic(pl.amount_atomic, primary.decimals)} ${primary.symbol}` : pl.amount_atomic;
    amountHTML = `<div class="alert alert-info">Fixed Amount: <strong>${escapeHTML(disp)}</strong></div>`;
  } else {
    amountHTML = `
      <label class="field">
        <span>Amount (USD or token units)</span>
        <input id="pl-amount" class="input" type="number" step="any" min="0.000001" placeholder="e.g. 25.00" required />
      </label>
      <label class="field">
        <span>Amount Currency</span>
        <select id="pl-currency" class="select">
          <option value="usd">USD (live quote)</option>
          <option value="token">Selected Token</option>
        </select>
      </label>
    `;
  }

  root.innerHTML = `
    <h2 style="margin:0 0 6px;">${escapeHTML(pl.title)}</h2>
    ${pl.description ? `<p class="muted small" style="margin-top:0;">${escapeHTML(pl.description)}</p>` : ""}
    ${amountHTML}
    <form id="pl-form">
      <label class="field">
        <span>Pay with Token</span>
        <select id="pl-token" class="select">${tokenOpts}</select>
      </label>
      <label class="field">
        <span>Receipt Email (optional)</span>
        <input id="pl-email" class="input" type="email" placeholder="you@example.com" />
      </label>
      <div id="pl-err" class="alert alert-error hidden"></div>
      <button type="submit" class="btn btn-accent" style="width:100%;">Continue to Payment</button>
    </form>
  `;

  document.getElementById("pl-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const errEl = document.getElementById("pl-err");
    errEl.classList.add("hidden");
    const body = {
      token: document.getElementById("pl-token").value,
      customer_email: document.getElementById("pl-email").value.trim(),
    };
    if (pl.amount_mode === "open") {
      const val = document.getElementById("pl-amount").value.trim();
      const curr = document.getElementById("pl-currency").value;
      if (curr === "usd") body.fiat_amount_usd = parseFloat(val);
      else body.amount = val;
    }
    try {
      const res = await apiFetch(`/v1/pay/${encodeURIComponent(pl.slug)}`, {
        method: "POST",
        auth: false,
        body: JSON.stringify(body),
      });
      const invId = res.invoice.id;
      window.history.replaceState({}, "", `/checkout/${invId}`);
      renderInvoice(res);
      subscribeSSE(invId);
    } catch (err) {
      errEl.textContent = err.message;
      errEl.classList.remove("hidden");
    }
  });
}

async function loadInvoice(id) {
  try {
    const data = await apiFetch(`/v1/checkout/${encodeURIComponent(id)}`, { auth: false });
    renderInvoice(data);
    subscribeSSE(id);
  } catch (err) {
    root.innerHTML = `<div class="alert alert-error">${escapeHTML(err.message)}</div>`;
  }
}

function subscribeSSE(id) {
  if (sseSource) sseSource.close();
  sseSource = new EventSource(`${API_BASE}/v1/checkout/${encodeURIComponent(id)}/events`);
  sseSource.addEventListener("update", async () => {
    try {
      const fresh = await apiFetch(`/v1/checkout/${encodeURIComponent(id)}`, { auth: false });
      renderInvoice(fresh);
    } catch {}
  });
}

function renderInvoice(payload) {
  const inv = payload.invoice;
  const network = payload.network || "devnet";
  netBadge.textContent = network;
  applyBranding(payload.branding);

  const tok = inv.token || { symbol: "TOKEN", decimals: 6, mint_address: "" };
  const expDisp = payload.amount_expected_display || formatAtomic(inv.amount_expected, tok.decimals);
  const recDisp = payload.amount_received_display || formatAtomic(inv.amount_received, tok.decimals);
  const remaining = Math.max(0, inv.amount_expected - inv.amount_received);
  const remDisp = formatAtomic(remaining, tok.decimals);

  const hasQR = Boolean(inv.solana_pay_url);
  const hasDeposit = Boolean(inv.deposit_address);
  if (!hasQR && hasDeposit) currentTab = "manual";
  if (hasQR && !hasDeposit) currentTab = "qr";

  const isTerminal = ["paid", "overpaid", "expired", "cancelled"].includes(inv.status);

  let statusBanner = "";
  if (inv.status === "paid" || inv.status === "overpaid") {
    if (window.parent && window.parent !== window) {
      window.parent.postMessage({ type: "solpay:paid", invoice: inv }, "*");
    }
    const lastTx = inv.payments?.length ? inv.payments[inv.payments.length - 1].tx_signature : "";
    statusBanner = `
      <div class="alert alert-success">
        <strong>Payment Confirmed!</strong> Received ${escapeHTML(recDisp)} ${escapeHTML(tok.symbol)}.
        ${lastTx ? `<div class="mt-1"><a href="${explorerTxURL(lastTx, network)}" target="_blank" rel="noopener">View transaction on Solana Explorer &rarr;</a></div>` : ""}
        ${inv.redirect_url ? `<div class="mt-1"><a class="btn btn-sm btn-accent" href="${escapeHTML(buildReturnURL(inv.redirect_url, inv))}">Return to Merchant</a></div>` : ""}
      </div>
    `;
  } else if (inv.status === "underpaid") {
    statusBanner = `<div class="alert alert-warn">Partial payment received (${escapeHTML(recDisp)} ${escapeHTML(tok.symbol)}). Please send the remaining <strong>${escapeHTML(remDisp)} ${escapeHTML(tok.symbol)}</strong>.</div>`;
  } else if (inv.status === "expired") {
    statusBanner = `<div class="alert alert-error">This invoice has expired. Please request a new checkout link.</div>`;
  } else if (inv.status === "cancelled") {
    statusBanner = `<div class="alert alert-error">This invoice was cancelled.</div>`;
  }

  const walletInfo = detectWalletProvider();
  const switchable = !isTerminal && Array.isArray(payload.available_tokens) && payload.available_tokens.length > 1;
  const switcherHTML = switchable ? `
    <div class="mt-2">
      <div class="small muted" style="margin-bottom:6px;font-weight:600;">Pay with</div>
      <div class="row" id="token-switcher">
        ${payload.available_tokens.map((t) => `
          <button type="button" class="btn btn-sm ${t.id === inv.token_id ? "btn-primary" : ""}" data-switch-tok="${escapeHTML(t.id)}">
            ${escapeHTML(t.symbol)}
          </button>
        `).join("")}
      </div>
    </div>
  ` : "";

  root.innerHTML = `
    <div class="between">
      <div>
        <div class="muted small">Invoice <span class="mono">${escapeHTML(inv.id)}</span></div>
        <div style="font-size:1.75rem;font-weight:800;margin-top:2px;">
          ${escapeHTML(expDisp)} <span style="color:var(--accent);">${escapeHTML(tok.symbol)}</span>
        </div>
        ${inv.fiat_amount_usd ? `<div class="muted small">&approx; $${Number(inv.fiat_amount_usd).toFixed(2)} USD (1 ${escapeHTML(tok.symbol)} = $${Number(inv.exchange_rate_usd).toFixed(4)})</div>` : ""}
      </div>
      <div style="text-align:right;">
        <span class="badge badge-${escapeHTML(inv.status)}">${escapeHTML(inv.status)}</span>
        ${!isTerminal ? `<div id="countdown" class="muted small mt-1"></div>` : ""}
      </div>
    </div>
    ${switcherHTML}

    <div class="mt-2">${statusBanner}</div>

    ${!isTerminal ? `
      <div class="tabs mt-1">
        ${hasQR ? `<button class="tab ${currentTab === "qr" ? "active" : ""}" data-tab="qr">Wallet / QR (Solana Pay)</button>` : ""}
        ${hasDeposit ? `<button class="tab ${currentTab === "manual" ? "active" : ""}" data-tab="manual">Manual / Exchange</button>` : ""}
      </div>

      <div id="pane-qr" class="${currentTab === "qr" ? "" : "hidden"}">
        <div id="qr-container" class="qr-box"></div>
        <div id="wallet-msg" class="alert alert-info hidden"></div>
        <button id="btn-wallet-pay" class="btn btn-primary" style="width:100%;">
          ${walletInfo ? `Pay with ${escapeHTML(walletInfo.name)}` : "Pay with Browser Wallet"}
        </button>
        <div class="row mt-1" style="justify-content:center;">
          <a href="${escapeHTML(inv.solana_pay_url)}" class="small">Open in Mobile Wallet App</a>
          <span class="muted">&middot;</span>
          <button id="btn-copy-uri" class="btn btn-sm">Copy Solana Pay URI</button>
        </div>
      </div>

      <div id="pane-manual" class="${currentTab === "manual" ? "" : "hidden"}">
        <div class="alert alert-info small">
          Send <strong>exact amount</strong> from any wallet or exchange (Coinbase, Binance, Kraken) on the <strong>Solana</strong> network.
        </div>
        <label class="field">
          <span>Unique Deposit Address</span>
          <div class="copy-box">
            <span class="mono">${escapeHTML(inv.deposit_address || "")}</span>
            <button id="btn-copy-addr" class="btn btn-sm">Copy</button>
          </div>
        </label>
        <label class="field">
          <span>Exact Amount (${escapeHTML(tok.symbol)})</span>
          <div class="copy-box">
            <span class="mono">${escapeHTML(remaining > 0 ? remDisp : expDisp)}</span>
            <button id="btn-copy-amt" class="btn btn-sm">Copy</button>
          </div>
        </label>
        ${tok.mint_address && tok.mint_address !== "SOL" ? `
          <div class="small muted">Token Mint: <span class="mono">${escapeHTML(tok.mint_address)}</span></div>
        ` : ""}
      </div>

      <div class="between mt-2 small muted" style="border-top:1px solid var(--border);padding-top:12px;">
        <span>Listening on Solana ${escapeHTML(network)}...</span>
        <span id="live-dot" style="color:var(--success);font-weight:600;">&bull; Live</span>
      </div>
    ` : ""}
  `;

  if (!isTerminal) {
    root.querySelectorAll("[data-switch-tok]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (btn.dataset.switchTok === inv.token_id) return;
        btn.disabled = true;
        try {
          const updated = await apiFetch(`/v1/checkout/${encodeURIComponent(inv.id)}/token`, {
            method: "POST",
            auth: false,
            body: JSON.stringify({ token: btn.dataset.switchTok }),
          });
          renderInvoice(updated);
        } catch (err) {
          btn.disabled = false;
          alert(err.message);
        }
      });
    });

    root.querySelectorAll(".tab").forEach((btn) => {
      btn.addEventListener("click", () => {
        currentTab = btn.dataset.tab;
        renderInvoice(payload);
      });
    });

    if (hasQR && currentTab === "qr") {
      renderQR(inv.solana_pay_url);
      document.getElementById("btn-copy-uri")?.addEventListener("click", (e) => copyText(inv.solana_pay_url, e.target));
      document.getElementById("btn-wallet-pay")?.addEventListener("click", async () => {
        const msgEl = document.getElementById("wallet-msg");
        msgEl.className = "alert alert-info";
        msgEl.textContent = "Awaiting wallet approval...";
        msgEl.classList.remove("hidden");
        try {
          const sig = await payInvoiceWithWallet(inv, network);
          msgEl.className = "alert alert-success";
          msgEl.innerHTML = `Transaction sent! Verifying on-chain... <a href="${explorerTxURL(sig, network)}" target="_blank" rel="noopener">Explorer</a>`;
          // Nudge backend to verify this tx signature immediately (retry a few times while confirming)
          for (let i = 0; i < 6; i++) {
            await new Promise((r) => setTimeout(r, 2000));
            try {
              const v = await apiFetch(`/v1/checkout/${encodeURIComponent(inv.id)}/verify`, {
                method: "POST",
                auth: false,
                body: JSON.stringify({ signature: sig }),
              });
              if (v.verified) {
                renderInvoice(v);
                break;
              }
            } catch {}
          }
        } catch (err) {
          msgEl.className = "alert alert-error";
          msgEl.textContent = err.message || "Wallet payment failed";
        }
      });
    }

    if (hasDeposit && currentTab === "manual") {
      document.getElementById("btn-copy-addr")?.addEventListener("click", (e) => copyText(inv.deposit_address, e.target));
      document.getElementById("btn-copy-amt")?.addEventListener("click", (e) => copyText(remaining > 0 ? remDisp : expDisp, e.target));
    }

    startCountdown(inv.expires_at);
  } else if (timerHandle) {
    clearInterval(timerHandle);
  }
}

function renderQR(uri) {
  const el = document.getElementById("qr-container");
  if (!el) return;
  if (typeof window.qrcode === "function") {
    const qr = window.qrcode(0, "M");
    qr.addData(uri);
    qr.make();
    el.innerHTML = qr.createSvgTag({ cellSize: 4, margin: 0, scalable: true });
  } else {
    el.innerHTML = `<div class="small muted" style="color:#111;text-align:center;">QR library offline.<br/>Use the URI or Manual tab.</div>`;
  }
}

function startCountdown(expiresISO) {
  if (timerHandle) clearInterval(timerHandle);
  const target = new Date(expiresISO).getTime();
  const tick = () => {
    const el = document.getElementById("countdown");
    if (!el) return;
    const diff = Math.max(0, Math.floor((target - Date.now()) / 1000));
    const m = Math.floor(diff / 60);
    const s = diff % 60;
    el.textContent = diff > 0 ? `Expires in ${m}:${String(s).padStart(2, "0")}` : "Expired";
  };
  tick();
  timerHandle = setInterval(tick, 1000);
}

init();
