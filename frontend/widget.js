(function () {
  if (window.SolanaPayGateway) return;

  const currentScript = document.currentScript;
  const baseOrigin = currentScript ? new URL(currentScript.src).origin : window.location.origin;

  let backdrop = null;
  let activeOnPaid = null;

  function close() {
    if (backdrop) {
      backdrop.remove();
      backdrop = null;
    }
    activeOnPaid = null;
  }

  function open(opts = {}) {
    close();
    const { linkSlug, invoiceId, onPaid } = opts;
    let src = "";
    if (invoiceId) src = `${baseOrigin}/checkout/${encodeURIComponent(invoiceId)}`;
    else if (linkSlug) src = `${baseOrigin}/pay/${encodeURIComponent(linkSlug)}`;
    else throw new Error("SolanaPayGateway.open requires linkSlug or invoiceId");

    activeOnPaid = typeof onPaid === "function" ? onPaid : null;

    backdrop = document.createElement("div");
    backdrop.style.cssText = [
      "position:fixed", "inset:0", "z-index:999999",
      "background:rgba(15,23,42,0.55)", "backdrop-filter:blur(4px)",
      "display:flex", "align-items:center", "justify-content:center", "padding:16px",
    ].join(";");

    const box = document.createElement("div");
    box.style.cssText = [
      "position:relative", "width:100%", "max-width:500px", "height:min(720px, 90vh)",
      "background:#f5f7fb", "border-radius:18px", "overflow:hidden",
      "box-shadow:0 24px 60px rgba(15,23,42,0.28)",
    ].join(";");

    const closeBtn = document.createElement("button");
    closeBtn.type = "button";
    closeBtn.textContent = "×";
    closeBtn.setAttribute("aria-label", "Close checkout");
    closeBtn.style.cssText = [
      "position:absolute", "top:12px", "right:12px", "z-index:2",
      "width:32px", "height:32px", "border-radius:999px",
      "border:1px solid #cbd5e1", "background:#fff", "color:#0f172a",
      "font-size:20px", "line-height:1", "cursor:pointer",
    ].join(";");
    closeBtn.addEventListener("click", close);

    const iframe = document.createElement("iframe");
    iframe.src = src;
    iframe.allow = "clipboard-write";
    iframe.style.cssText = "width:100%;height:100%;border:0;display:block;";

    box.appendChild(closeBtn);
    box.appendChild(iframe);
    backdrop.appendChild(box);
    backdrop.addEventListener("click", (e) => { if (e.target === backdrop) close(); });
    document.body.appendChild(backdrop);
  }

  window.addEventListener("message", (event) => {
    if (event.origin !== baseOrigin) return;
    if (event.data && event.data.type === "solpay:paid") {
      if (activeOnPaid) activeOnPaid(event.data.invoice);
    }
  });

  document.addEventListener("click", (e) => {
    const el = e.target.closest("[data-solpay-link], [data-solpay-invoice]");
    if (!el) return;
    e.preventDefault();
    open({
      linkSlug: el.getAttribute("data-solpay-link"),
      invoiceId: el.getAttribute("data-solpay-invoice"),
    });
  });

  window.SolanaPayGateway = { open, close };
})();
