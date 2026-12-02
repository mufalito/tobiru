import {
  API_BASE, apiFetch, copyText, escapeHTML, explorerTxURL, formatAtomic, getStoredAPIKey, setStoredAPIKey, shortAddr,
} from "/shared/api.js";

const authGate = document.getElementById("auth-gate");
const dashApp = document.getElementById("dash-app");
const viewRoot = document.getElementById("view-root");
const modalBackdrop = document.getElementById("modal-backdrop");
const modalContent = document.getElementById("modal-content");

let activeView = "overview";
let cachedTokens = [];

document.getElementById("btn-set-key").addEventListener("click", () => {
  setStoredAPIKey("");
  showAuthGate();
});

document.getElementById("auth-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const key = document.getElementById("auth-key-input").value.trim();
  const errEl = document.getElementById("auth-err");
  errEl.classList.add("hidden");
  setStoredAPIKey(key);
  try {
    await verifyAndBoot();
  } catch (err) {
    setStoredAPIKey("");
    errEl.textContent = err.message;
    errEl.classList.remove("hidden");
  }
});

document.querySelectorAll("#nav-tabs .tab").forEach((btn) => {
  btn.addEventListener("click", () => {
    activeView = btn.dataset.view;
    document.querySelectorAll("#nav-tabs .tab").forEach((t) => t.classList.toggle("active", t === btn));
    renderActiveView();
  });
});

modalBackdrop.addEventListener("click", (e) => {
  if (e.target === modalBackdrop) closeModal();
});

function openModal(html) {
  modalContent.innerHTML = html;
  modalBackdrop.classList.remove("hidden");
}

function closeModal() {
  modalBackdrop.classList.add("hidden");
  modalContent.innerHTML = "";
}

function showAuthGate() {
  authGate.classList.remove("hidden");
  dashApp.classList.add("hidden");
}

async function verifyAndBoot() {
  const statsRes = await apiFetch("/v1/stats");
  document.getElementById("dash-net").textContent = statsRes.network;
  document.getElementById("dash-treasury").textContent = `Treasury: ${shortAddr(statsRes.treasury_address)}`;
  authGate.classList.add("hidden");
  dashApp.classList.remove("hidden");
  const tokRes = await apiFetch("/v1/tokens");
  cachedTokens = tokRes.data || [];
  renderActiveView();
}

async function renderActiveView() {
  viewRoot.innerHTML = `<p class="muted">Loading...</p>`;
  try {
    switch (activeView) {
      case "overview": return await renderOverview();
      case "invoices": return await renderInvoices();
      case "links": return await renderLinks();
      case "sweeps": return await renderSweeps();
      case "tokens": return await renderTokens();
      case "webhooks": return await renderWebhooks();
      case "keys": return await renderAPIKeys();
      case "settings": return await renderSettings();
    }
  } catch (err) {
    if (err.status === 401) return showAuthGate();
    viewRoot.innerHTML = `<div class="alert alert-error">${escapeHTML(err.message)}</div>`;
  }
}

async function renderOverview() {
  const [statsRes, invRes] = await Promise.all([apiFetch("/v1/stats"), apiFetch("/v1/invoices?limit=10")]);
  const s = statsRes.stats;
  const volRows = (s.volume_by_token || []).map((v) => `
    <tr>
      <td><strong>${escapeHTML(v.symbol)}</strong></td>
      <td class="mono">${escapeHTML(formatAtomic(v.total_atomic, v.decimals))}</td>
      <td>${v.payment_count}</td>
    </tr>
  `).join("");

  const recentRows = (invRes.data || []).map((inv) => `
    <tr>
      <td class="mono"><a href="/checkout/${escapeHTML(inv.id)}" target="_blank">${escapeHTML(inv.id)}</a></td>
      <td>${escapeHTML(formatAtomic(inv.amount_expected, inv.token?.decimals || 6))} ${escapeHTML(inv.token?.symbol || "")}</td>
      <td><span class="badge badge-${escapeHTML(inv.status)}">${escapeHTML(inv.status)}</span></td>
      <td class="small muted">${escapeHTML(inv.payment_mode)}</td>
      <td class="small muted">${new Date(inv.created_at).toLocaleString()}</td>
    </tr>
  `).join("") || `<tr><td colspan="5" class="muted">No invoices yet.</td></tr>`;

  viewRoot.innerHTML = `
    <div class="grid-4">
      <div class="card"><div class="stat-label">Total Invoices</div><div class="stat-value">${s.total_invoices}</div></div>
      <div class="card"><div class="stat-label">Paid</div><div class="stat-value" style="color:var(--success);">${s.paid_invoices}</div></div>
      <div class="card"><div class="stat-label">Pending</div><div class="stat-value">${s.pending_invoices}</div></div>
      <div class="card"><div class="stat-label">Active Links</div><div class="stat-value">${s.active_links}</div></div>
    </div>

    <div class="grid-2">
      <div class="card">
        <div class="between mb-2"><strong>Volume by Token</strong><span class="small muted">Sweeps queued: ${s.pending_sweeps}</span></div>
        <div class="table-wrap"><table><thead><tr><th>Token</th><th>Total Received</th><th>Payments</th></tr></thead><tbody>${volRows}</tbody></table></div>
      </div>
      <div class="card">
        <div class="between mb-2"><strong>Gateway Configuration</strong></div>
        <div class="small">
          <div class="mb-2"><span class="muted">Network:</span> <strong>${escapeHTML(statsRes.network)}</strong></div>
          <div class="mb-2"><span class="muted">Treasury Wallet:</span><div class="mono">${escapeHTML(statsRes.treasury_address)}</div></div>
          <div class="mb-2"><span class="muted">SPL Auto-Sweeper Fee Payer:</span> <strong>${statsRes.spl_sweeper_fee_payer_ok ? "Configured" : "Not configured (SOL sweeps still active)"}</strong></div>
          <div class="mb-2"><span class="muted">Underpayment Tolerance:</span> <strong>${((statsRes.underpayment_tolerance_bps || 0) / 100).toFixed(2)}%</strong></div>
          <div><span class="muted">Jupiter Auto-Swap to USDC:</span> <strong>${statsRes.auto_swap_to_usdc ? "Enabled (Mainnet)" : "Disabled"}</strong></div>
        </div>
      </div>
    </div>

    <div class="card mt-2">
      <div class="between mb-2"><strong>Recent Invoices</strong><button id="ov-new-inv" class="btn btn-sm btn-accent">+ New Invoice</button></div>
      <div class="table-wrap"><table><thead><tr><th>ID</th><th>Amount</th><th>Status</th><th>Mode</th><th>Created</th></tr></thead><tbody>${recentRows}</tbody></table></div>
    </div>
  `;
  document.getElementById("ov-new-inv").addEventListener("click", openCreateInvoiceModal);
}

async function renderInvoices() {
  const res = await apiFetch("/v1/invoices?limit=50");
  const rows = (res.data || []).map((inv) => {
    const checkoutURL = `${window.location.origin}/checkout/${inv.id}`;
    return `
      <tr>
        <td class="mono">${escapeHTML(inv.id)}</td>
        <td><strong>${escapeHTML(formatAtomic(inv.amount_expected, inv.token?.decimals || 6))} ${escapeHTML(inv.token?.symbol || "")}</strong>
          ${inv.fiat_amount_usd ? `<div class="small muted">$${Number(inv.fiat_amount_usd).toFixed(2)}</div>` : ""}
        </td>
        <td><span class="badge badge-${escapeHTML(inv.status)}">${escapeHTML(inv.status)}</span></td>
        <td class="small muted">${escapeHTML(inv.payment_mode)}</td>
        <td>
          <div class="row">
            <a class="btn btn-sm" href="${checkoutURL}" target="_blank">Checkout</a>
            <button class="btn btn-sm copy-inv" data-url="${checkoutURL}">Copy URL</button>
            ${inv.status === "pending" ? `<button class="btn btn-sm btn-danger cancel-inv" data-id="${escapeHTML(inv.id)}">Cancel</button>` : ""}
          </div>
        </td>
      </tr>
    `;
  }).join("") || `<tr><td colspan="5" class="muted">No invoices created yet.</td></tr>`;

  viewRoot.innerHTML = `
    <div class="card">
      <div class="between mb-2">
        <h3 style="margin:0;">Invoices</h3>
        <div class="row">
          <button id="btn-export-csv" class="btn">Export CSV</button>
          <button id="btn-new-inv" class="btn btn-accent">+ Create Invoice</button>
        </div>
      </div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>Invoice ID</th><th>Amount</th><th>Status</th><th>Mode</th><th>Actions</th></tr></thead>
          <tbody>${rows}</tbody>
        </table>
      </div>
    </div>
  `;

  document.getElementById("btn-new-inv").addEventListener("click", openCreateInvoiceModal);
  document.getElementById("btn-export-csv").addEventListener("click", async () => {
    const res = await fetch(`${API_BASE}/v1/invoices/export.csv`, {
      headers: { Authorization: `Bearer ${getStoredAPIKey()}` },
    });
    if (!res.ok) return alert("CSV export failed");
    const blob = await res.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `tobiru-invoices-${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  });
  viewRoot.querySelectorAll(".copy-inv").forEach((b) => b.addEventListener("click", () => copyText(b.dataset.url, b)));
  viewRoot.querySelectorAll(".cancel-inv").forEach((b) => b.addEventListener("click", async () => {
    await apiFetch(`/v1/invoices/${b.dataset.id}/cancel`, { method: "POST" });
    renderInvoices();
  }));
}

function openCreateInvoiceModal() {
  const enabled = cachedTokens.filter((t) => t.enabled);
  const opts = enabled.map((t) => `<option value="${escapeHTML(t.id)}">${escapeHTML(t.symbol)} (${escapeHTML(t.name)})</option>`).join("");
  openModal(`
    <h3 style="margin-top:0;">Create Invoice</h3>
    <form id="inv-form">
      <label class="field"><span>Token</span><select id="inv-tok" class="select">${opts}</select></label>
      <label class="field"><span>Pricing Mode</span>
        <select id="inv-price-mode" class="select">
          <option value="token">Exact Token Amount</option>
          <option value="usd">USD Amount (Live Oracle Quote)</option>
        </select>
      </label>
      <label class="field"><span id="inv-amt-label">Amount</span><input id="inv-amt" class="input" type="number" step="any" min="0.000001" placeholder="25.00" required /></label>
      <label class="field"><span>Payment Detection Mode</span>
        <select id="inv-mode" class="select">
          <option value="hybrid">Hybrid (Solana Pay QR + Unique Deposit Address)</option>
          <option value="reference">Solana Pay Reference Only (Non-custodial)</option>
          <option value="deposit_address">Unique Deposit Address Only</option>
        </select>
      </label>
      <label class="field"><span>Memo / Order Reference (optional)</span><input id="inv-memo" class="input" placeholder="order_123" /></label>
      <label class="field"><span>Redirect URL after payment (optional)</span><input id="inv-redir" class="input" type="url" placeholder="https://yourstore.com/thank-you" /></label>
      <div id="inv-err" class="alert alert-error hidden"></div>
      <div class="row" style="justify-content:flex-end;">
        <button type="button" class="btn" id="inv-cancel">Cancel</button>
        <button type="submit" class="btn btn-accent">Create Invoice</button>
      </div>
    </form>
  `);
  document.getElementById("inv-cancel").addEventListener("click", closeModal);
  document.getElementById("inv-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const errEl = document.getElementById("inv-err");
    errEl.classList.add("hidden");
    const pm = document.getElementById("inv-price-mode").value;
    const val = document.getElementById("inv-amt").value.trim();
    const payload = {
      token: document.getElementById("inv-tok").value,
      payment_mode: document.getElementById("inv-mode").value,
      memo: document.getElementById("inv-memo").value.trim(),
      redirect_url: document.getElementById("inv-redir").value.trim(),
    };
    if (pm === "usd") payload.fiat_amount_usd = parseFloat(val);
    else payload.amount = val;
    try {
      await apiFetch("/v1/invoices", { method: "POST", body: JSON.stringify(payload) });
      closeModal();
      renderActiveView();
    } catch (err) {
      errEl.textContent = err.message;
      errEl.classList.remove("hidden");
    }
  });
}

async function renderLinks() {
  const res = await apiFetch("/v1/payment_links");
  const rows = (res.data || []).map((item) => {
    const pl = item.payment_link;
    const amt = pl.amount_mode === "fixed_usd" ? `$${Number(pl.fiat_amount_usd).toFixed(2)} USD` : (pl.amount_mode === "open" ? "Open" : `${pl.amount_atomic} atomic`);
    return `
      <tr>
        <td><strong>${escapeHTML(pl.title)}</strong><div class="small muted mono">/pay/${escapeHTML(pl.slug)}</div></td>
        <td>${escapeHTML(amt)}</td>
        <td><span class="badge ${pl.active ? "badge-active" : "badge-expired"}">${pl.active ? "active" : "inactive"}</span></td>
        <td>
          <div class="row">
            <a class="btn btn-sm" href="${escapeHTML(item.url)}" target="_blank">Open</a>
            <button class="btn btn-sm copy-pl" data-url="${escapeHTML(item.url)}">Copy Link</button>
            <button class="btn btn-sm embed-pl" data-slug="${escapeHTML(pl.slug)}">Embed</button>
            <button class="btn btn-sm toggle-pl" data-id="${escapeHTML(pl.id)}" data-active="${pl.active ? "0" : "1"}">${pl.active ? "Disable" : "Enable"}</button>
          </div>
        </td>
      </tr>
    `;
  }).join("") || `<tr><td colspan="4" class="muted">No payment links yet.</td></tr>`;

  viewRoot.innerHTML = `
    <div class="card">
      <div class="between mb-2">
        <h3 style="margin:0;">Payment Links</h3>
        <button id="btn-new-pl" class="btn btn-accent">+ Create Payment Link</button>
      </div>
      <div class="table-wrap"><table><thead><tr><th>Title / Slug</th><th>Amount</th><th>Status</th><th>Actions</th></tr></thead><tbody>${rows}</tbody></table></div>
    </div>
  `;
  document.getElementById("btn-new-pl").addEventListener("click", openCreateLinkModal);
  viewRoot.querySelectorAll(".copy-pl").forEach((b) => b.addEventListener("click", () => copyText(b.dataset.url, b)));
  viewRoot.querySelectorAll(".embed-pl").forEach((b) => b.addEventListener("click", () => {
    const snippet = `<script src="${window.location.origin}/widget.js"><\/script>\n<button data-solpay-link="${b.dataset.slug}">Pay with Solana</button>`;
    openModal(`
      <h3 style="margin-top:0;">Embed Checkout Modal</h3>
      <p class="small muted">Paste this snippet on any website to open your hosted checkout in a modal overlay:</p>
      <pre class="mono" style="background:var(--surface-2);border:1px solid var(--border);padding:12px;border-radius:8px;overflow:auto;">${escapeHTML(snippet)}</pre>
      <div class="row mt-2" style="justify-content:flex-end;">
        <button class="btn btn-primary" id="copy-embed">Copy Snippet</button>
        <button class="btn" id="m-close">Close</button>
      </div>
    `);
    document.getElementById("copy-embed").addEventListener("click", (e) => copyText(snippet, e.target));
    document.getElementById("m-close").addEventListener("click", closeModal);
  }));
  viewRoot.querySelectorAll(".toggle-pl").forEach((b) => b.addEventListener("click", async () => {
    await apiFetch(`/v1/payment_links/${b.dataset.id}`, { method: "PATCH", body: JSON.stringify({ active: b.dataset.active === "1" }) });
    renderLinks();
  }));
}

function openCreateLinkModal() {
  openModal(`
    <h3 style="margin-top:0;">Create Payment Link</h3>
    <form id="pl-create-form">
      <label class="field"><span>Title</span><input id="plc-title" class="input" placeholder="Pro Subscription" required /></label>
      <label class="field"><span>Description (optional)</span><input id="plc-desc" class="input" placeholder="Monthly access" /></label>
      <label class="field"><span>Amount Mode</span>
        <select id="plc-mode" class="select">
          <option value="fixed_usd">Fixed USD (Customer chooses any enabled token)</option>
          <option value="open">Open Amount (Donations / Tips)</option>
        </select>
      </label>
      <label class="field" id="plc-usd-wrap"><span>Price (USD)</span><input id="plc-usd" class="input" type="number" step="any" min="0.01" placeholder="29.00" /></label>
      <label class="field"><span>Redirect URL after payment (optional)</span><input id="plc-redir" class="input" type="url" placeholder="https://yourstore.com/thank-you" /></label>
      <div id="plc-err" class="alert alert-error hidden"></div>
      <div class="row" style="justify-content:flex-end;">
        <button type="button" class="btn" id="plc-cancel">Cancel</button>
        <button type="submit" class="btn btn-accent">Create Link</button>
      </div>
    </form>
  `);
  document.getElementById("plc-cancel").addEventListener("click", closeModal);
  document.getElementById("plc-mode").addEventListener("change", (e) => {
    document.getElementById("plc-usd-wrap").classList.toggle("hidden", e.target.value !== "fixed_usd");
  });
  document.getElementById("pl-create-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const errEl = document.getElementById("plc-err");
    errEl.classList.add("hidden");
    const mode = document.getElementById("plc-mode").value;
    const body = {
      title: document.getElementById("plc-title").value.trim(),
      description: document.getElementById("plc-desc").value.trim(),
      amount_mode: mode,
      payment_mode: "hybrid",
      redirect_url: document.getElementById("plc-redir").value.trim(),
    };
    if (mode === "fixed_usd") body.fiat_amount_usd = parseFloat(document.getElementById("plc-usd").value);
    try {
      await apiFetch("/v1/payment_links", { method: "POST", body: JSON.stringify(body) });
      closeModal();
      renderLinks();
    } catch (err) {
      errEl.textContent = err.message;
      errEl.classList.remove("hidden");
    }
  });
}

async function renderSweeps() {
  const res = await apiFetch("/v1/sweeps?limit=50");
  const network = res.network || "devnet";
  const rows = (res.data || []).map((j) => {
    const tok = cachedTokens.find((t) => t.id === j.token_id);
    const amt = tok ? `${formatAtomic(j.amount_atomic, tok.decimals)} ${tok.symbol}` : `${j.amount_atomic} atomic`;
    const badgeCls = j.status === "confirmed" ? "badge-paid" : (j.status === "pending" || j.status === "submitted" ? "badge-pending" : "badge-failed");
    return `
      <tr>
        <td class="mono small">${escapeHTML(j.invoice_id)}</td>
        <td><strong>${escapeHTML(amt)}</strong><div class="mono small muted">${escapeHTML(shortAddr(j.deposit_address))}</div></td>
        <td><span class="badge ${badgeCls}">${escapeHTML(j.status)}</span>
          ${j.last_error ? `<div class="small muted" style="max-width:240px;">${escapeHTML(j.last_error)}</div>` : ""}
        </td>
        <td>${j.tx_signature ? `<a class="mono small" href="${explorerTxURL(j.tx_signature, network)}" target="_blank" rel="noopener">${escapeHTML(shortAddr(j.tx_signature))} &rarr;</a>` : `<span class="muted small">—</span>`}</td>
        <td>${j.status !== "confirmed" ? `<button class="btn btn-sm retry-swp" data-id="${escapeHTML(j.id)}">Retry</button>` : `<span class="small muted">Done</span>`}</td>
      </tr>
    `;
  }).join("") || `<tr><td colspan="5" class="muted">No sweep jobs yet. Payments to unique deposit addresses appear here automatically.</td></tr>`;

  viewRoot.innerHTML = `
    <div class="card">
      <div class="between mb-2">
        <div>
          <h3 style="margin:0;">Deposit Address Auto-Sweeper</h3>
          <div class="small muted">SPL Fee Payer: <strong>${res.spl_sweeper_fee_payer_ok ? "Configured" : "Not configured"}</strong> &middot; Jupiter Auto-Swap to USDC: <strong>${res.auto_swap_to_usdc ? "Enabled" : "Disabled"}</strong></div>
        </div>
        <button id="btn-ref-swp" class="btn btn-sm">Refresh</button>
      </div>
      <div class="table-wrap"><table><thead><tr><th>Invoice</th><th>Amount / Deposit Addr</th><th>Status</th><th>Sweep Tx</th><th>Action</th></tr></thead><tbody>${rows}</tbody></table></div>
    </div>
  `;
  document.getElementById("btn-ref-swp").addEventListener("click", renderSweeps);
  viewRoot.querySelectorAll(".retry-swp").forEach((b) => b.addEventListener("click", async () => {
    await apiFetch(`/v1/sweeps/${b.dataset.id}/retry`, { method: "POST" });
    renderSweeps();
  }));
}

async function renderTokens() {
  const res = await apiFetch("/v1/tokens");
  cachedTokens = res.data || [];
  const rows = cachedTokens.map((t) => `
    <tr>
      <td><strong>${escapeHTML(t.symbol)}</strong><div class="small muted">${escapeHTML(t.name)}</div></td>
      <td class="mono">${escapeHTML(t.mint_address)}</td>
      <td><span class="badge badge-pending">${escapeHTML(t.token_program === "token_2022" ? "Token-2022" : "SPL")}</span></td>
      <td>${t.decimals}</td>
      <td>${t.fixed_usd_price ? `$${t.fixed_usd_price} (peg)` : (t.price_mint ? "Jupiter/CG" : "Auto")}</td>
      <td><span class="badge ${t.enabled ? "badge-active" : "badge-expired"}">${t.enabled ? "enabled" : "disabled"}</span></td>
      <td><button class="btn btn-sm toggle-tok" data-id="${escapeHTML(t.id)}" data-en="${t.enabled ? "0" : "1"}">${t.enabled ? "Disable" : "Enable"}</button></td>
    </tr>
  `).join("");

  viewRoot.innerHTML = `
    <div class="card">
      <div class="between mb-2">
        <h3 style="margin:0;">Enabled Tokens (SOL, SPL &amp; Token-2022)</h3>
        <button id="btn-add-tok" class="btn btn-accent">+ Add SPL Token</button>
      </div>
      <div class="table-wrap"><table><thead><tr><th>Token</th><th>Mint Address</th><th>Program</th><th>Decimals</th><th>Pricing</th><th>Status</th><th>Action</th></tr></thead><tbody>${rows}</tbody></table></div>
    </div>
  `;
  document.getElementById("btn-add-tok").addEventListener("click", openAddTokenModal);
  viewRoot.querySelectorAll(".toggle-tok").forEach((b) => b.addEventListener("click", async () => {
    await apiFetch(`/v1/tokens/${b.dataset.id}`, { method: "PATCH", body: JSON.stringify({ enabled: b.dataset.en === "1" }) });
    renderTokens();
  }));
}

function openAddTokenModal() {
  openModal(`
    <h3 style="margin-top:0;">Add SPL Token</h3>
    <form id="tok-form">
      <label class="field"><span>Symbol</span><input id="tk-sym" class="input" placeholder="BONK" required /></label>
      <label class="field"><span>Name</span><input id="tk-name" class="input" placeholder="Bonk" /></label>
      <label class="field"><span>SPL Mint Address</span><input id="tk-mint" class="input mono" placeholder="DezXAZ8z7PnrnRJjz3wXBoRgixCa6xjnB7YaB1pPB263" required /></label>
      <label class="field"><span>Token Program</span>
        <select id="tk-prog" class="select">
          <option value="">Auto-detect from RPC (Recommended)</option>
          <option value="spl">Classic SPL Token</option>
          <option value="token_2022">Token-2022 (Token Extensions)</option>
        </select>
      </label>
      <label class="field"><span>Decimals (optional — auto-fetched from RPC if empty)</span><input id="tk-dec" class="input" type="number" min="0" max="18" /></label>
      <label class="field"><span>Mainnet Price Mint (optional, for Devnet tokens)</span><input id="tk-pmint" class="input mono" /></label>
      <label class="field"><span>Fixed USD Price (optional, e.g. 1.0 for stablecoins)</span><input id="tk-fixed" class="input" type="number" step="any" /></label>
      <div id="tk-err" class="alert alert-error hidden"></div>
      <div class="row" style="justify-content:flex-end;">
        <button type="button" class="btn" id="tk-cancel">Cancel</button>
        <button type="submit" class="btn btn-accent">Add Token</button>
      </div>
    </form>
  `);
  document.getElementById("tk-cancel").addEventListener("click", closeModal);
  document.getElementById("tok-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const errEl = document.getElementById("tk-err");
    errEl.classList.add("hidden");
    const body = {
      symbol: document.getElementById("tk-sym").value.trim(),
      name: document.getElementById("tk-name").value.trim(),
      mint_address: document.getElementById("tk-mint").value.trim(),
      token_program: document.getElementById("tk-prog").value,
      price_mint: document.getElementById("tk-pmint").value.trim(),
    };
    const dec = document.getElementById("tk-dec").value.trim();
    if (dec !== "") body.decimals = parseInt(dec, 10);
    const fixed = document.getElementById("tk-fixed").value.trim();
    if (fixed !== "") body.fixed_usd_price = parseFloat(fixed);
    try {
      await apiFetch("/v1/tokens", { method: "POST", body: JSON.stringify(body) });
      closeModal();
      renderTokens();
    } catch (err) {
      errEl.textContent = err.message;
      errEl.classList.remove("hidden");
    }
  });
}

async function renderWebhooks() {
  const res = await apiFetch("/v1/webhooks");
  const rows = (res.data || []).map((wh) => `
    <tr>
      <td><div class="mono">${escapeHTML(wh.url)}</div><div class="small muted">${escapeHTML(wh.description || "")}</div></td>
      <td class="mono small">${escapeHTML(wh.secret)}</td>
      <td class="small">${escapeHTML((wh.events || []).join(", "))}</td>
      <td>
        <div class="row">
          <button class="btn btn-sm test-wh" data-id="${escapeHTML(wh.id)}">Send Test</button>
          <button class="btn btn-sm logs-wh" data-id="${escapeHTML(wh.id)}">Logs</button>
          <button class="btn btn-sm btn-danger del-wh" data-id="${escapeHTML(wh.id)}">Delete</button>
        </div>
      </td>
    </tr>
  `).join("") || `<tr><td colspan="4" class="muted">No webhook endpoints configured.</td></tr>`;

  viewRoot.innerHTML = `
    <div class="card">
      <div class="between mb-2">
        <h3 style="margin:0;">Webhooks (HMAC-SHA256)</h3>
        <button id="btn-add-wh" class="btn btn-accent">+ Add Endpoint</button>
      </div>
      <div class="table-wrap"><table><thead><tr><th>URL</th><th>Signing Secret</th><th>Events</th><th>Actions</th></tr></thead><tbody>${rows}</tbody></table></div>
    </div>
  `;
  document.getElementById("btn-add-wh").addEventListener("click", () => {
    openModal(`
      <h3 style="margin-top:0;">Add Webhook Endpoint</h3>
      <form id="wh-form">
        <label class="field"><span>Endpoint URL</span><input id="wh-url" class="input" type="url" placeholder="https://yourapp.com/webhooks/solana" required /></label>
        <label class="field"><span>Description (optional)</span><input id="wh-desc" class="input" placeholder="Production order fulfillment" /></label>
        <div id="wh-err" class="alert alert-error hidden"></div>
        <div class="row" style="justify-content:flex-end;">
          <button type="button" class="btn" id="wh-cancel">Cancel</button>
          <button type="submit" class="btn btn-accent">Create Endpoint</button>
        </div>
      </form>
    `);
    document.getElementById("wh-cancel").addEventListener("click", closeModal);
    document.getElementById("wh-form").addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        await apiFetch("/v1/webhooks", {
          method: "POST",
          body: JSON.stringify({ url: document.getElementById("wh-url").value.trim(), description: document.getElementById("wh-desc").value.trim(), events: ["*"] }),
        });
        closeModal();
        renderWebhooks();
      } catch (err) {
        const el = document.getElementById("wh-err");
        el.textContent = err.message;
        el.classList.remove("hidden");
      }
    });
  });

  viewRoot.querySelectorAll(".test-wh").forEach((b) => b.addEventListener("click", async () => {
    b.disabled = true;
    const del = await apiFetch(`/v1/webhooks/${b.dataset.id}/test`, { method: "POST" });
    b.disabled = false;
    openModal(`
      <h3 style="margin-top:0;">Test Webhook Result</h3>
      <div class="alert ${del.status === "delivered" ? "alert-success" : "alert-error"}">
        Status: <strong>${escapeHTML(del.status)}</strong> (HTTP ${del.http_status})
      </div>
      <div class="small muted">Response Body:</div>
      <pre class="mono" style="background:var(--bg);padding:10px;border-radius:8px;overflow:auto;">${escapeHTML(del.response_body || "(empty)")}</pre>
      <div class="row mt-2" style="justify-content:flex-end;"><button class="btn" id="m-close">Close</button></div>
    `);
    document.getElementById("m-close").addEventListener("click", closeModal);
  }));

  viewRoot.querySelectorAll(".logs-wh").forEach((b) => b.addEventListener("click", async () => {
    const res = await apiFetch(`/v1/webhooks/${b.dataset.id}/deliveries`);
    const rows = (res.data || []).map((d) => `
      <tr>
        <td class="small">${escapeHTML(d.event_type)}</td>
        <td><span class="badge badge-${escapeHTML(d.status)}">${escapeHTML(d.status)}</span></td>
        <td>${d.http_status}</td>
        <td>${d.attempts}</td>
      </tr>
    `).join("") || `<tr><td colspan="4" class="muted">No deliveries yet.</td></tr>`;
    openModal(`
      <h3 style="margin-top:0;">Delivery Logs</h3>
      <table><thead><tr><th>Event</th><th>Status</th><th>HTTP</th><th>Attempts</th></tr></thead><tbody>${rows}</tbody></table>
      <div class="row mt-2" style="justify-content:flex-end;"><button class="btn" id="m-close">Close</button></div>
    `);
    document.getElementById("m-close").addEventListener("click", closeModal);
  }));

  viewRoot.querySelectorAll(".del-wh").forEach((b) => b.addEventListener("click", async () => {
    await apiFetch(`/v1/webhooks/${b.dataset.id}`, { method: "DELETE" });
    renderWebhooks();
  }));
}

async function renderAPIKeys() {
  const res = await apiFetch("/v1/api_keys");
  const rows = (res.data || []).map((k) => `
    <tr>
      <td><strong>${escapeHTML(k.name)}</strong></td>
      <td class="mono">${escapeHTML(k.prefix)}...</td>
      <td><span class="badge ${k.active ? "badge-active" : "badge-expired"}">${k.active ? "active" : "revoked"}</span></td>
      <td class="small muted">${k.last_used_at ? new Date(k.last_used_at).toLocaleString() : "Never"}</td>
      <td>${k.active ? `<button class="btn btn-sm btn-danger rev-key" data-id="${escapeHTML(k.id)}">Revoke</button>` : ""}</td>
    </tr>
  `).join("");

  viewRoot.innerHTML = `
    <div class="card">
      <div class="between mb-2">
        <h3 style="margin:0;">API Keys</h3>
        <button id="btn-new-key" class="btn btn-accent">+ Generate API Key</button>
      </div>
      <div class="table-wrap"><table><thead><tr><th>Name</th><th>Prefix</th><th>Status</th><th>Last Used</th><th>Action</th></tr></thead><tbody>${rows}</tbody></table></div>
    </div>
  `;
  document.getElementById("btn-new-key").addEventListener("click", async () => {
    const name = prompt("Name for this API key:", "Backend Integration");
    if (!name) return;
    const created = await apiFetch("/v1/api_keys", { method: "POST", body: JSON.stringify({ name }) });
    openModal(`
      <h3 style="margin-top:0;">New API Key Created</h3>
      <div class="alert alert-warn">Copy this secret now — it will not be shown again!</div>
      <div class="copy-box"><span class="mono">${escapeHTML(created.secret)}</span><button class="btn btn-sm" id="copy-new-k">Copy</button></div>
      <div class="row mt-2" style="justify-content:flex-end;"><button class="btn btn-accent" id="m-close">Done</button></div>
    `);
    document.getElementById("copy-new-k").addEventListener("click", (e) => copyText(created.secret, e.target));
    document.getElementById("m-close").addEventListener("click", () => { closeModal(); renderAPIKeys(); });
  });
  viewRoot.querySelectorAll(".rev-key").forEach((b) => b.addEventListener("click", async () => {
    await apiFetch(`/v1/api_keys/${b.dataset.id}`, { method: "DELETE" });
    renderAPIKeys();
  }));
}

async function renderSettings() {
  const res = await apiFetch("/v1/settings");
  const b = res.branding || { store_name: "Tobiru", logo_url: "", brand_color: "#2563eb", support_email: "" };
  viewRoot.innerHTML = `
    <div class="card" style="max-width:600px;">
      <h3 style="margin-top:0;">Custom Checkout Branding</h3>
      <p class="small muted">Customize how your Hosted Checkout and Embeddable Widget appear to customers.</p>
      <form id="settings-form">
        <label class="field">
          <span>Store / Brand Name</span>
          <input id="set-name" class="input" value="${escapeHTML(b.store_name)}" required />
        </label>
        <label class="field">
          <span>Logo URL (optional, square PNG/SVG)</span>
          <input id="set-logo" class="input" type="url" value="${escapeHTML(b.logo_url || "")}" placeholder="https://yourstore.com/logo.png" />
        </label>
        <label class="field">
          <span>Primary Brand Color</span>
          <div class="row">
            <input id="set-color-picker" type="color" value="${escapeHTML(b.brand_color || "#2563eb")}" style="width:48px;height:40px;border:1px solid var(--border);border-radius:8px;padding:2px;background:#fff;cursor:pointer;" />
            <input id="set-color" class="input mono" style="flex:1;" value="${escapeHTML(b.brand_color || "#2563eb")}" pattern="^#[0-9a-fA-F]{6}$" required />
          </div>
        </label>
        <label class="field">
          <span>Support Email (optional, shown in checkout footer)</span>
          <input id="set-email" class="input" type="email" value="${escapeHTML(b.support_email || "")}" placeholder="support@yourstore.com" />
        </label>
        <div id="set-msg" class="alert hidden"></div>
        <button type="submit" class="btn btn-primary">Save Branding</button>
      </form>
    </div>
  `;

  const picker = document.getElementById("set-color-picker");
  const textInput = document.getElementById("set-color");
  picker.addEventListener("input", () => { textInput.value = picker.value; });
  textInput.addEventListener("input", () => {
    if (/^#[0-9a-fA-F]{6}$/.test(textInput.value)) picker.value = textInput.value;
  });

  document.getElementById("settings-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const msg = document.getElementById("set-msg");
    msg.classList.add("hidden");
    try {
      await apiFetch("/v1/settings", {
        method: "PATCH",
        body: JSON.stringify({
          store_name: document.getElementById("set-name").value.trim(),
          logo_url: document.getElementById("set-logo").value.trim(),
          brand_color: document.getElementById("set-color").value.trim(),
          support_email: document.getElementById("set-email").value.trim(),
        }),
      });
      msg.className = "alert alert-success";
      msg.textContent = "Branding saved! Open any checkout link to see your updated theme.";
      msg.classList.remove("hidden");
    } catch (err) {
      msg.className = "alert alert-error";
      msg.textContent = err.message;
      msg.classList.remove("hidden");
    }
  });
}

if (getStoredAPIKey()) {
  verifyAndBoot().catch(() => showAuthGate());
} else {
  showAuthGate();
}
