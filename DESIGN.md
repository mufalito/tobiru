# DESIGN.md — Tobiru (Sapphire Fintech Light)

> Design tokens and visual guidelines for keeping the Merchant Dashboard and Hosted Checkout cohesive, legible, and trustworthy.

## 1. Visual Direction & Principles
- **Clarity Over Flash:** Financial interfaces earn trust through high contrast, generous whitespace, crisp 1px borders, and restrained color usage.
- **Sapphire Blue Primary:** Deep cobalt/sapphire blue (`#1d4ed8` / `#2563eb`) anchors primary actions, active navigation, and focus rings; emerald green (`#059669`) is reserved strictly for confirmed/paid states so status is scannable at a glance.
- **Monospace Precision:** Wallet addresses, transaction signatures, invoice IDs, and crypto amounts always render in `JetBrains Mono` with tabular numerals (`font-variant-numeric: tabular-nums`).

## 2. Design Tokens

```yaml
color:
  canvas: "#f5f7fb"          # Soft cool slate-blue page background
  surface: "#ffffff"         # Primary card & sidebar background
  surface_subtle: "#f8fafc"  # Table headers, copy boxes, secondary pills
  border: "#e2e8f0"          # Crisp 1px hairlines
  border_strong: "#cbd5e1"   # Interactive hover borders

  text_primary: "#0f172a"    # Slate-900 ink
  text_secondary: "#475569"  # Slate-600 labels & secondary copy
  text_muted: "#64748b"      # Slate-500 captions & timestamps

  primary: "#2563eb"         # Sapphire Blue 600 (buttons, links, active accents)
  primary_hover: "#1d4ed8"   # Sapphire Blue 700
  primary_soft: "#eff6ff"    # Sapphire Blue 50 (active nav pill, info callout)
  primary_ring: "rgba(37, 99, 235, 0.22)"

  success: "#059669"         # Emerald 600 (paid, delivered, active)
  success_soft: "#ecfdf5"
  warning: "#d97706"         # Amber 600 (underpaid, caution)
  warning_soft: "#fffbeb"
  danger: "#dc2626"          # Red 600 (expired, failed, revoke)
  danger_soft: "#fef2f2"

typography:
  sans: "'Plus Jakarta Sans', Inter, -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif"
  mono: "'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, monospace"
  scale:
    display: "1.85rem / 1.2 / 700"
    h2: "1.25rem / 1.3 / 700"
    h3: "1.02rem / 1.4 / 600"
    body: "0.92rem / 1.5 / 400"
    small: "0.82rem / 1.45 / 500"

radius:
  sm: "8px"
  md: "12px"
  lg: "16px"
  pill: "999px"

elevation:
  card: "0 1px 2px rgba(15, 23, 42, 0.04), 0 4px 16px rgba(15, 23, 42, 0.04)"
  modal: "0 20px 50px rgba(15, 23, 42, 0.16)"
```

## 3. Layout Architecture
- **Merchant Dashboard (`/dashboard/`):** Fixed 248px left sidebar (brand identity, vertical navigation pills, quick link to `/docs`, treasury & network footer) paired with a fluid main content workspace (`max-width: 1120px`). Collapses cleanly into a top bar on narrow viewports.
- **Hosted Checkout (`/checkout/:id`, `/pay/:slug`):** Centered 480px elevated card on a subtle radial sapphire-tinted light canvas, with a segmented pill switcher between **Wallet / QR (Solana Pay)** and **Manual / Exchange**, live countdown, and instant Explorer confirmation banner.
