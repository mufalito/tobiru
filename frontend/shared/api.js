// Shared API client for the decoupled frontend.
// Override window.GATEWAY_API_BASE if hosting frontend on a separate domain.
export const API_BASE = window.GATEWAY_API_BASE || "";

const STORAGE_KEY = "sol_gateway_api_key";

export function getStoredAPIKey() {
  return localStorage.getItem(STORAGE_KEY) || "";
}

export function setStoredAPIKey(key) {
  if (key) localStorage.setItem(STORAGE_KEY, key.trim());
  else localStorage.removeItem(STORAGE_KEY);
}

export async function apiFetch(path, opts = {}) {
  const headers = Object.assign({ "Content-Type": "application/json" }, opts.headers || {});
  if (opts.auth !== false) {
    const key = getStoredAPIKey();
    if (key) headers["Authorization"] = `Bearer ${key}`;
  }
  const res = await fetch(API_BASE + path, { ...opts, headers });
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = { raw: text }; }
  if (!res.ok) {
    const msg = data?.error?.message || data?.message || `HTTP ${res.status}`;
    const err = new Error(msg);
    err.status = res.status;
    err.data = data;
    throw err;
  }
  return data;
}

export function formatAtomic(atomic, decimals) {
  const num = Number(atomic || 0) / Math.pow(10, decimals || 0);
  return num.toLocaleString(undefined, { maximumFractionDigits: Math.min(decimals || 6, 9) });
}

export function shortAddr(addr) {
  if (!addr || addr.length < 12) return addr || "";
  return `${addr.slice(0, 6)}...${addr.slice(-6)}`;
}

export function explorerTxURL(sig, network) {
  const cluster = network === "mainnet" ? "" : "?cluster=devnet";
  return `https://explorer.solana.com/tx/${sig}${cluster}`;
}

export async function copyText(text, btn) {
  await navigator.clipboard.writeText(text);
  if (btn) {
    const orig = btn.textContent;
    btn.textContent = "Copied!";
    setTimeout(() => { btn.textContent = orig; }, 1400);
  }
}

export function escapeHTML(str) {
  return String(str ?? "").replace(/[&<>"']/g, (c) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[c]));
}
