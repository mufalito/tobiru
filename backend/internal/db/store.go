package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var ErrNotFound = errors.New("not found")

// --- Tokens ---

func (s *Store) ListTokens(onlyEnabled bool) ([]Token, error) {
	q := `SELECT id, symbol, name, mint_address, decimals, network, token_program, enabled, price_mint, fixed_usd_price, logo_url, created_at FROM tokens`
	if onlyEnabled {
		q += ` WHERE enabled = 1`
	}
	q += ` ORDER BY created_at ASC`

	rows, err := s.DB.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Token
	for rows.Next() {
		tok, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, tok)
	}
	return out, rows.Err()
}

func (s *Store) GetToken(idOrMint string) (*Token, error) {
	row := s.DB.QueryRow(`
		SELECT id, symbol, name, mint_address, decimals, network, token_program, enabled, price_mint, fixed_usd_price, logo_url, created_at
		FROM tokens WHERE id = ? OR mint_address = ? OR UPPER(symbol) = UPPER(?) LIMIT 1`,
		idOrMint, idOrMint, idOrMint,
	)
	tok, err := scanToken(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &tok, nil
}

func (s *Store) CreateToken(tok *Token) error {
	if tok.TokenProgram == "" {
		tok.TokenProgram = TokenProgramSPL
	}
	var fixed sql.NullFloat64
	if tok.FixedUSDPrice != nil {
		fixed = sql.NullFloat64{Float64: *tok.FixedUSDPrice, Valid: true}
	}
	_, err := s.DB.Exec(`
		INSERT INTO tokens (id, symbol, name, mint_address, decimals, network, token_program, enabled, price_mint, fixed_usd_price, logo_url, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tok.ID, tok.Symbol, tok.Name, tok.MintAddress, tok.Decimals, tok.Network, tok.TokenProgram,
		boolToInt(tok.Enabled), tok.PriceMint, fixed, tok.LogoURL, formatTime(tok.CreatedAt),
	)
	return err
}

func (s *Store) UpdateToken(id string, enabled *bool, priceMint *string, fixedUSD *float64, clearFixed bool) (*Token, error) {
	tok, err := s.GetToken(id)
	if err != nil {
		return nil, err
	}
	if enabled != nil {
		tok.Enabled = *enabled
	}
	if priceMint != nil {
		tok.PriceMint = *priceMint
	}
	if clearFixed {
		tok.FixedUSDPrice = nil
	} else if fixedUSD != nil {
		tok.FixedUSDPrice = fixedUSD
	}
	var fixed sql.NullFloat64
	if tok.FixedUSDPrice != nil {
		fixed = sql.NullFloat64{Float64: *tok.FixedUSDPrice, Valid: true}
	}
	_, err = s.DB.Exec(`UPDATE tokens SET enabled = ?, price_mint = ?, fixed_usd_price = ? WHERE id = ?`,
		boolToInt(tok.Enabled), tok.PriceMint, fixed, tok.ID)
	if err != nil {
		return nil, err
	}
	return tok, nil
}

func (s *Store) DeleteToken(id string) error {
	res, err := s.DB.Exec(`DELETE FROM tokens WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanToken(sc scanner) (Token, error) {
	var tok Token
	var enabled int
	var fixed sql.NullFloat64
	var createdAt string
	err := sc.Scan(&tok.ID, &tok.Symbol, &tok.Name, &tok.MintAddress, &tok.Decimals, &tok.Network,
		&tok.TokenProgram, &enabled, &tok.PriceMint, &fixed, &tok.LogoURL, &createdAt)
	if err != nil {
		return tok, err
	}
	if tok.TokenProgram == "" {
		tok.TokenProgram = TokenProgramSPL
	}
	tok.Enabled = enabled == 1
	if fixed.Valid {
		v := fixed.Float64
		tok.FixedUSDPrice = &v
	}
	tok.CreatedAt = parseTime(createdAt)
	return tok, nil
}

// --- Payment Links ---

func (s *Store) CreatePaymentLink(pl *PaymentLink) error {
	tokensJSON, _ := json.Marshal(pl.AllowedTokenIDs)
	metaJSON, _ := json.Marshal(pl.Metadata)
	var fiat sql.NullFloat64
	if pl.FiatAmountUSD != nil {
		fiat = sql.NullFloat64{Float64: *pl.FiatAmountUSD, Valid: true}
	}
	_, err := s.DB.Exec(`
		INSERT INTO payment_links
		(id, slug, title, description, amount_mode, amount_atomic, fiat_amount_usd, allowed_token_ids, payment_mode, active, redirect_url, metadata, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pl.ID, pl.Slug, pl.Title, pl.Description, pl.AmountMode, pl.AmountAtomic, fiat,
		string(tokensJSON), pl.PaymentMode, boolToInt(pl.Active), pl.RedirectURL, string(metaJSON), formatTime(pl.CreatedAt),
	)
	return err
}

func (s *Store) ListPaymentLinks() ([]PaymentLink, error) {
	rows, err := s.DB.Query(`
		SELECT id, slug, title, description, amount_mode, amount_atomic, fiat_amount_usd, allowed_token_ids, payment_mode, active, redirect_url, metadata, created_at
		FROM payment_links ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PaymentLink
	for rows.Next() {
		pl, err := scanPaymentLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, pl)
	}
	return out, rows.Err()
}

func (s *Store) GetPaymentLink(idOrSlug string) (*PaymentLink, error) {
	row := s.DB.QueryRow(`
		SELECT id, slug, title, description, amount_mode, amount_atomic, fiat_amount_usd, allowed_token_ids, payment_mode, active, redirect_url, metadata, created_at
		FROM payment_links WHERE id = ? OR slug = ? LIMIT 1`, idOrSlug, idOrSlug)
	pl, err := scanPaymentLink(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &pl, nil
}

func (s *Store) SetPaymentLinkActive(id string, active bool) (*PaymentLink, error) {
	res, err := s.DB.Exec(`UPDATE payment_links SET active = ? WHERE id = ?`, boolToInt(active), id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return s.GetPaymentLink(id)
}

func scanPaymentLink(sc scanner) (PaymentLink, error) {
	var pl PaymentLink
	var fiat sql.NullFloat64
	var tokensRaw, metaRaw, createdAt string
	var active int
	err := sc.Scan(&pl.ID, &pl.Slug, &pl.Title, &pl.Description, &pl.AmountMode, &pl.AmountAtomic,
		&fiat, &tokensRaw, &pl.PaymentMode, &active, &pl.RedirectURL, &metaRaw, &createdAt)
	if err != nil {
		return pl, err
	}
	if fiat.Valid {
		v := fiat.Float64
		pl.FiatAmountUSD = &v
	}
	_ = json.Unmarshal([]byte(tokensRaw), &pl.AllowedTokenIDs)
	if pl.AllowedTokenIDs == nil {
		pl.AllowedTokenIDs = []string{}
	}
	_ = json.Unmarshal([]byte(metaRaw), &pl.Metadata)
	if pl.Metadata == nil {
		pl.Metadata = map[string]any{}
	}
	pl.Active = active == 1
	pl.CreatedAt = parseTime(createdAt)
	return pl, nil
}

// --- Invoices ---

func (s *Store) CreateInvoice(inv *Invoice) error {
	metaJSON, _ := json.Marshal(inv.Metadata)
	var linkID, refPub, depAddr, paidAt sql.NullString
	var fiat, rate sql.NullFloat64
	if inv.PaymentLinkID != nil {
		linkID = sql.NullString{String: *inv.PaymentLinkID, Valid: true}
	}
	if inv.ReferencePubkey != nil {
		refPub = sql.NullString{String: *inv.ReferencePubkey, Valid: true}
	}
	if inv.DepositAddress != nil {
		depAddr = sql.NullString{String: *inv.DepositAddress, Valid: true}
	}
	if inv.PaidAt != nil {
		paidAt = sql.NullString{String: formatTime(*inv.PaidAt), Valid: true}
	}
	if inv.FiatAmountUSD != nil {
		fiat = sql.NullFloat64{Float64: *inv.FiatAmountUSD, Valid: true}
	}
	if inv.ExchangeRateUSD != nil {
		rate = sql.NullFloat64{Float64: *inv.ExchangeRateUSD, Valid: true}
	}

	_, err := s.DB.Exec(`
		INSERT INTO invoices (
			id, payment_link_id, status, payment_mode, token_id, amount_expected, amount_received,
			fiat_amount_usd, exchange_rate_usd, recipient_address, reference_pubkey, deposit_address,
			deposit_privkey_enc, solana_pay_url, memo, customer_email, redirect_url, metadata,
			expires_at, paid_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		inv.ID, linkID, inv.Status, inv.PaymentMode, inv.TokenID, inv.AmountExpected, inv.AmountReceived,
		fiat, rate, inv.RecipientAddress, refPub, depAddr,
		inv.DepositPrivkeyEnc, inv.SolanaPayURL, inv.Memo, inv.CustomerEmail, inv.RedirectURL, string(metaJSON),
		formatTime(inv.ExpiresAt), paidAt, formatTime(inv.CreatedAt), formatTime(inv.UpdatedAt),
	)
	return err
}

const invoiceSelectCols = `
	id, payment_link_id, status, payment_mode, token_id, amount_expected, amount_received,
	fiat_amount_usd, exchange_rate_usd, recipient_address, reference_pubkey, deposit_address,
	deposit_privkey_enc, solana_pay_url, memo, customer_email, redirect_url, metadata,
	expires_at, paid_at, created_at, updated_at`

func (s *Store) GetInvoice(id string) (*Invoice, error) {
	row := s.DB.QueryRow(`SELECT `+invoiceSelectCols+` FROM invoices WHERE id = ?`, id)
	inv, err := scanInvoice(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if tok, err := s.GetToken(inv.TokenID); err == nil {
		inv.Token = tok
	}
	if payments, err := s.ListPaymentsByInvoice(inv.ID); err == nil {
		inv.Payments = payments
	}
	return &inv, nil
}

func (s *Store) ListInvoices(status string, limit int) ([]Invoice, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if status != "" {
		rows, err = s.DB.Query(`SELECT `+invoiceSelectCols+` FROM invoices WHERE status = ? ORDER BY created_at DESC LIMIT ?`, status, limit)
	} else {
		rows, err = s.DB.Query(`SELECT `+invoiceSelectCols+` FROM invoices ORDER BY created_at DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tokenCache := map[string]*Token{}
	var out []Invoice
	for rows.Next() {
		inv, err := scanInvoice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		tid := out[i].TokenID
		tok, ok := tokenCache[tid]
		if !ok {
			if t, err := s.GetToken(tid); err == nil {
				tok = t
				tokenCache[tid] = t
			}
		}
		out[i].Token = tok
	}
	return out, nil
}

func (s *Store) ListWatchableInvoices() ([]Invoice, error) {
	rows, err := s.DB.Query(`
		SELECT `+invoiceSelectCols+` FROM invoices
		WHERE status IN (?, ?, ?) ORDER BY created_at ASC`,
		InvoiceStatusPending, InvoiceStatusConfirming, InvoiceStatusUnderpaid,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invoice
	for rows.Next() {
		inv, err := scanInvoice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if tok, err := s.GetToken(out[i].TokenID); err == nil {
			out[i].Token = tok
		}
	}
	return out, nil
}

func (s *Store) UpdateInvoiceStatus(id, status string, amountReceived int64, paidAt *time.Time) error {
	var paidVal sql.NullString
	if paidAt != nil {
		paidVal = sql.NullString{String: formatTime(*paidAt), Valid: true}
	}
	_, err := s.DB.Exec(`
		UPDATE invoices SET status = ?, amount_received = ?, paid_at = COALESCE(?, paid_at), updated_at = ?
		WHERE id = ?`,
		status, amountReceived, paidVal, formatTime(time.Now().UTC()), id,
	)
	return err
}

func (s *Store) SwitchInvoiceToken(id, tokenID string, amountExpected int64, exchangeRate float64, solanaPayURL string) error {
	_, err := s.DB.Exec(`
		UPDATE invoices
		SET token_id = ?, amount_expected = ?, exchange_rate_usd = ?, solana_pay_url = ?, updated_at = ?
		WHERE id = ? AND status = ? AND amount_received = 0`,
		tokenID, amountExpected, exchangeRate, solanaPayURL, formatTime(time.Now().UTC()), id, InvoiceStatusPending,
	)
	return err
}

func (s *Store) ListInvoicesWithPayments(status string, limit int) ([]Invoice, error) {
	list, err := s.ListInvoices(status, limit)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if payments, err := s.ListPaymentsByInvoice(list[i].ID); err == nil {
			list[i].Payments = payments
		}
	}
	return list, nil
}

func scanInvoice(sc scanner) (Invoice, error) {
	var inv Invoice
	var linkID, refPub, depAddr, paidAt sql.NullString
	var fiat, rate sql.NullFloat64
	var metaRaw, expiresAt, createdAt, updatedAt string

	err := sc.Scan(
		&inv.ID, &linkID, &inv.Status, &inv.PaymentMode, &inv.TokenID, &inv.AmountExpected, &inv.AmountReceived,
		&fiat, &rate, &inv.RecipientAddress, &refPub, &depAddr,
		&inv.DepositPrivkeyEnc, &inv.SolanaPayURL, &inv.Memo, &inv.CustomerEmail, &inv.RedirectURL, &metaRaw,
		&expiresAt, &paidAt, &createdAt, &updatedAt,
	)
	if err != nil {
		return inv, err
	}
	if linkID.Valid {
		v := linkID.String
		inv.PaymentLinkID = &v
	}
	if refPub.Valid {
		v := refPub.String
		inv.ReferencePubkey = &v
	}
	if depAddr.Valid {
		v := depAddr.String
		inv.DepositAddress = &v
	}
	if fiat.Valid {
		v := fiat.Float64
		inv.FiatAmountUSD = &v
	}
	if rate.Valid {
		v := rate.Float64
		inv.ExchangeRateUSD = &v
	}
	if paidAt.Valid {
		t := parseTime(paidAt.String)
		inv.PaidAt = &t
	}
	_ = json.Unmarshal([]byte(metaRaw), &inv.Metadata)
	if inv.Metadata == nil {
		inv.Metadata = map[string]any{}
	}
	inv.ExpiresAt = parseTime(expiresAt)
	inv.CreatedAt = parseTime(createdAt)
	inv.UpdatedAt = parseTime(updatedAt)
	return inv, nil
}

// --- Payments ---

func (s *Store) PaymentExists(txSignature string) (bool, error) {
	var c int
	err := s.DB.QueryRow(`SELECT COUNT(1) FROM payments WHERE tx_signature = ?`, txSignature).Scan(&c)
	return c > 0, err
}

func (s *Store) CreatePayment(p *Payment) error {
	_, err := s.DB.Exec(`
		INSERT INTO payments (id, invoice_id, tx_signature, sender_address, destination_address, token_id, amount_atomic, slot, commitment, detection_method, detected_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.InvoiceID, p.TxSignature, p.SenderAddress, p.DestinationAddress, p.TokenID,
		p.AmountAtomic, p.Slot, p.Commitment, p.DetectionMethod, formatTime(p.DetectedAt),
	)
	return err
}

func (s *Store) ListPaymentsByInvoice(invoiceID string) ([]Payment, error) {
	rows, err := s.DB.Query(`
		SELECT id, invoice_id, tx_signature, sender_address, destination_address, token_id, amount_atomic, slot, commitment, detection_method, detected_at
		FROM payments WHERE invoice_id = ? ORDER BY detected_at ASC`, invoiceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Payment
	for rows.Next() {
		var p Payment
		var detectedAt string
		if err := rows.Scan(&p.ID, &p.InvoiceID, &p.TxSignature, &p.SenderAddress, &p.DestinationAddress,
			&p.TokenID, &p.AmountAtomic, &p.Slot, &p.Commitment, &p.DetectionMethod, &detectedAt); err != nil {
			return nil, err
		}
		p.DetectedAt = parseTime(detectedAt)
		out = append(out, p)
	}
	return out, rows.Err()
}

// --- Sweep Jobs ---

func (s *Store) CreateSweepJob(job *SweepJob) error {
	_, err := s.DB.Exec(`
		INSERT INTO sweep_jobs (id, invoice_id, deposit_address, token_id, amount_atomic, status, tx_signature, attempts, last_error, next_attempt_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		job.ID, job.InvoiceID, job.DepositAddress, job.TokenID, job.AmountAtomic, job.Status,
		job.TxSignature, job.Attempts, job.LastError, formatTime(job.NextAttemptAt), formatTime(job.CreatedAt), formatTime(job.UpdatedAt),
	)
	return err
}

func (s *Store) ListDueSweepJobs(now time.Time, limit int) ([]SweepJob, error) {
	rows, err := s.DB.Query(`
		SELECT id, invoice_id, deposit_address, token_id, amount_atomic, status, tx_signature, attempts, last_error, next_attempt_at, created_at, updated_at
		FROM sweep_jobs
		WHERE status IN (?, ?) AND next_attempt_at <= ?
		ORDER BY next_attempt_at ASC LIMIT ?`,
		SweepStatusPending, SweepStatusFailed, formatTime(now), limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SweepJob
	for rows.Next() {
		var j SweepJob
		var nextAt, createdAt, updatedAt string
		if err := rows.Scan(&j.ID, &j.InvoiceID, &j.DepositAddress, &j.TokenID, &j.AmountAtomic,
			&j.Status, &j.TxSignature, &j.Attempts, &j.LastError, &nextAt, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		j.NextAttemptAt = parseTime(nextAt)
		j.CreatedAt = parseTime(createdAt)
		j.UpdatedAt = parseTime(updatedAt)
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) UpdateSweepJob(id, status, txSig, lastErr string, attempts int, nextAttempt time.Time) error {
	_, err := s.DB.Exec(`
		UPDATE sweep_jobs SET status = ?, tx_signature = ?, last_error = ?, attempts = ?, next_attempt_at = ?, updated_at = ?
		WHERE id = ?`,
		status, txSig, lastErr, attempts, formatTime(nextAttempt), formatTime(time.Now().UTC()), id,
	)
	return err
}

func (s *Store) ListSweepJobs(limit int) ([]SweepJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.DB.Query(`
		SELECT id, invoice_id, deposit_address, token_id, amount_atomic, status, tx_signature, attempts, last_error, next_attempt_at, created_at, updated_at
		FROM sweep_jobs ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SweepJob
	for rows.Next() {
		var j SweepJob
		var nextAt, createdAt, updatedAt string
		if err := rows.Scan(&j.ID, &j.InvoiceID, &j.DepositAddress, &j.TokenID, &j.AmountAtomic,
			&j.Status, &j.TxSignature, &j.Attempts, &j.LastError, &nextAt, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		j.NextAttemptAt = parseTime(nextAt)
		j.CreatedAt = parseTime(createdAt)
		j.UpdatedAt = parseTime(updatedAt)
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) RetrySweepJob(id string) error {
	now := formatTime(time.Now().UTC())
	res, err := s.DB.Exec(`
		UPDATE sweep_jobs SET status = ?, last_error = '', next_attempt_at = ?, updated_at = ?
		WHERE id = ? AND status != ?`,
		SweepStatusPending, now, now, id, SweepStatusConfirmed,
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Webhooks ---

func (s *Store) CreateWebhookEndpoint(ep *WebhookEndpoint) error {
	eventsJSON, _ := json.Marshal(ep.Events)
	_, err := s.DB.Exec(`
		INSERT INTO webhook_endpoints (id, url, secret, events, enabled, description, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ep.ID, ep.URL, ep.Secret, string(eventsJSON), boolToInt(ep.Enabled), ep.Description, formatTime(ep.CreatedAt),
	)
	return err
}

func (s *Store) ListWebhookEndpoints(onlyEnabled bool) ([]WebhookEndpoint, error) {
	q := `SELECT id, url, secret, events, enabled, description, created_at FROM webhook_endpoints`
	if onlyEnabled {
		q += ` WHERE enabled = 1`
	}
	q += ` ORDER BY created_at DESC`
	rows, err := s.DB.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WebhookEndpoint
	for rows.Next() {
		ep, err := scanWebhookEndpoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ep)
	}
	return out, rows.Err()
}

func (s *Store) GetWebhookEndpoint(id string) (*WebhookEndpoint, error) {
	row := s.DB.QueryRow(`SELECT id, url, secret, events, enabled, description, created_at FROM webhook_endpoints WHERE id = ?`, id)
	ep, err := scanWebhookEndpoint(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &ep, nil
}

func (s *Store) DeleteWebhookEndpoint(id string) error {
	res, err := s.DB.Exec(`DELETE FROM webhook_endpoints WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func scanWebhookEndpoint(sc scanner) (WebhookEndpoint, error) {
	var ep WebhookEndpoint
	var eventsRaw, createdAt string
	var enabled int
	if err := sc.Scan(&ep.ID, &ep.URL, &ep.Secret, &eventsRaw, &enabled, &ep.Description, &createdAt); err != nil {
		return ep, err
	}
	_ = json.Unmarshal([]byte(eventsRaw), &ep.Events)
	if ep.Events == nil {
		ep.Events = []string{"*"}
	}
	ep.Enabled = enabled == 1
	ep.CreatedAt = parseTime(createdAt)
	return ep, nil
}

func (s *Store) CreateWebhookDelivery(d *WebhookDelivery) error {
	_, err := s.DB.Exec(`
		INSERT INTO webhook_deliveries (id, endpoint_id, event_id, event_type, payload, status, http_status, response_body, attempts, next_attempt_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.EndpointID, d.EventID, d.EventType, d.Payload, d.Status,
		d.HTTPStatus, d.ResponseBody, d.Attempts, formatTime(d.NextAttemptAt), formatTime(d.CreatedAt), formatTime(d.UpdatedAt),
	)
	return err
}

func (s *Store) ListDueWebhookDeliveries(now time.Time, limit int) ([]WebhookDelivery, error) {
	rows, err := s.DB.Query(`
		SELECT id, endpoint_id, event_id, event_type, payload, status, http_status, response_body, attempts, next_attempt_at, created_at, updated_at
		FROM webhook_deliveries
		WHERE status IN (?, ?) AND next_attempt_at <= ?
		ORDER BY next_attempt_at ASC LIMIT ?`,
		WebhookStatusPending, WebhookStatusFailed, formatTime(now), limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanWebhookDeliveries(rows)
}

func (s *Store) ListWebhookDeliveriesByEndpoint(endpointID string, limit int) ([]WebhookDelivery, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.DB.Query(`
		SELECT id, endpoint_id, event_id, event_type, payload, status, http_status, response_body, attempts, next_attempt_at, created_at, updated_at
		FROM webhook_deliveries
		WHERE endpoint_id = ? ORDER BY created_at DESC LIMIT ?`, endpointID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanWebhookDeliveries(rows)
}

func (s *Store) UpdateWebhookDelivery(id, status string, httpStatus int, respBody string, attempts int, nextAttempt time.Time) error {
	if len(respBody) > 1024 {
		respBody = respBody[:1024]
	}
	_, err := s.DB.Exec(`
		UPDATE webhook_deliveries SET status = ?, http_status = ?, response_body = ?, attempts = ?, next_attempt_at = ?, updated_at = ?
		WHERE id = ?`,
		status, httpStatus, respBody, attempts, formatTime(nextAttempt), formatTime(time.Now().UTC()), id,
	)
	return err
}

func scanWebhookDeliveries(rows *sql.Rows) ([]WebhookDelivery, error) {
	var out []WebhookDelivery
	for rows.Next() {
		var d WebhookDelivery
		var nextAt, createdAt, updatedAt string
		if err := rows.Scan(&d.ID, &d.EndpointID, &d.EventID, &d.EventType, &d.Payload,
			&d.Status, &d.HTTPStatus, &d.ResponseBody, &d.Attempts, &nextAt, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		d.NextAttemptAt = parseTime(nextAt)
		d.CreatedAt = parseTime(createdAt)
		d.UpdatedAt = parseTime(updatedAt)
		out = append(out, d)
	}
	return out, rows.Err()
}

// --- API Keys ---

func (s *Store) CountAPIKeys() (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(1) FROM api_keys WHERE active = 1`).Scan(&n)
	return n, err
}

func (s *Store) CreateAPIKey(k *APIKey) error {
	_, err := s.DB.Exec(`
		INSERT INTO api_keys (id, name, prefix, key_hash, role, active, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		k.ID, k.Name, k.Prefix, k.KeyHash, k.Role, boolToInt(k.Active), formatTime(k.CreatedAt),
	)
	return err
}

func (s *Store) GetAPIKeyByHash(hash string) (*APIKey, error) {
	row := s.DB.QueryRow(`SELECT id, name, prefix, key_hash, role, active, last_used_at, created_at FROM api_keys WHERE key_hash = ? AND active = 1`, hash)
	var k APIKey
	var active int
	var lastUsed sql.NullString
	var createdAt string
	if err := row.Scan(&k.ID, &k.Name, &k.Prefix, &k.KeyHash, &k.Role, &active, &lastUsed, &createdAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	k.Active = active == 1
	if lastUsed.Valid {
		t := parseTime(lastUsed.String)
		k.LastUsedAt = &t
	}
	k.CreatedAt = parseTime(createdAt)
	return &k, nil
}

func (s *Store) TouchAPIKey(id string) {
	_, _ = s.DB.Exec(`UPDATE api_keys SET last_used_at = ? WHERE id = ?`, formatTime(time.Now().UTC()), id)
}

func (s *Store) ListAPIKeys() ([]APIKey, error) {
	rows, err := s.DB.Query(`SELECT id, name, prefix, key_hash, role, active, last_used_at, created_at FROM api_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		var k APIKey
		var active int
		var lastUsed sql.NullString
		var createdAt string
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.KeyHash, &k.Role, &active, &lastUsed, &createdAt); err != nil {
			return nil, err
		}
		k.Active = active == 1
		if lastUsed.Valid {
			t := parseTime(lastUsed.String)
			k.LastUsedAt = &t
		}
		k.CreatedAt = parseTime(createdAt)
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) RevokeAPIKey(id string) error {
	res, err := s.DB.Exec(`UPDATE api_keys SET active = 0 WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Idempotency Keys ---

func (s *Store) GetIdempotencyRecord(key string) (*IdempotencyRecord, error) {
	row := s.DB.QueryRow(`
		SELECT key, method, path, request_hash, response_status, response_body, created_at, expires_at
		FROM idempotency_keys WHERE key = ?`, key)
	var rec IdempotencyRecord
	var createdAt, expiresAt string
	if err := row.Scan(&rec.Key, &rec.Method, &rec.Path, &rec.RequestHash, &rec.ResponseStatus, &rec.ResponseBody, &createdAt, &expiresAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rec.CreatedAt = parseTime(createdAt)
	rec.ExpiresAt = parseTime(expiresAt)
	if time.Now().UTC().After(rec.ExpiresAt) {
		_, _ = s.DB.Exec(`DELETE FROM idempotency_keys WHERE key = ?`, key)
		return nil, ErrNotFound
	}
	return &rec, nil
}

func (s *Store) SaveIdempotencyRecord(rec *IdempotencyRecord) error {
	_, err := s.DB.Exec(`
		INSERT OR REPLACE INTO idempotency_keys (key, method, path, request_hash, response_status, response_body, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.Key, rec.Method, rec.Path, rec.RequestHash, rec.ResponseStatus, rec.ResponseBody,
		formatTime(rec.CreatedAt), formatTime(rec.ExpiresAt),
	)
	return err
}

// --- Dashboard Stats ---

func (s *Store) GetDashboardStats() (*DashboardStats, error) {
	stats := &DashboardStats{VolumeByToken: []TokenVolumeRow{}}
	_ = s.DB.QueryRow(`SELECT COUNT(1) FROM invoices`).Scan(&stats.TotalInvoices)
	_ = s.DB.QueryRow(`SELECT COUNT(1) FROM invoices WHERE status IN (?, ?)`, InvoiceStatusPaid, InvoiceStatusOverpaid).Scan(&stats.PaidInvoices)
	_ = s.DB.QueryRow(`SELECT COUNT(1) FROM invoices WHERE status IN (?, ?, ?)`, InvoiceStatusPending, InvoiceStatusConfirming, InvoiceStatusUnderpaid).Scan(&stats.PendingInvoices)
	_ = s.DB.QueryRow(`SELECT COUNT(1) FROM invoices WHERE status = ?`, InvoiceStatusExpired).Scan(&stats.ExpiredInvoices)
	_ = s.DB.QueryRow(`SELECT COUNT(1) FROM payment_links WHERE active = 1`).Scan(&stats.ActiveLinks)
	_ = s.DB.QueryRow(`SELECT COUNT(1) FROM sweep_jobs WHERE status IN (?, ?, ?)`, SweepStatusPending, SweepStatusFailed, SweepStatusPausedNoFeePayer).Scan(&stats.PendingSweeps)

	rows, err := s.DB.Query(`
		SELECT t.id, t.symbol, t.decimals, COALESCE(SUM(p.amount_atomic), 0), COUNT(p.id)
		FROM tokens t
		LEFT JOIN payments p ON p.token_id = t.id
		WHERE t.enabled = 1
		GROUP BY t.id, t.symbol, t.decimals
		ORDER BY t.created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("volume stats: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r TokenVolumeRow
		if err := rows.Scan(&r.TokenID, &r.Symbol, &r.Decimals, &r.TotalAtomic, &r.PaymentCount); err != nil {
			return nil, err
		}
		stats.VolumeByToken = append(stats.VolumeByToken, r)
	}
	return stats, rows.Err()
}

// --- Settings / Custom Branding ---

func (s *Store) GetBrandingSettings() BrandingSettings {
	b := BrandingSettings{
		StoreName:  "Tobiru",
		BrandColor: "#2563eb",
	}
	rows, err := s.DB.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return b
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			continue
		}
		switch k {
		case "store_name":
			if v != "" {
				b.StoreName = v
			}
		case "logo_url":
			b.LogoURL = v
		case "brand_color":
			if v != "" {
				b.BrandColor = v
			}
		case "support_email":
			b.SupportEmail = v
		}
	}
	return b
}

func (s *Store) SaveBrandingSettings(b BrandingSettings) error {
	pairs := map[string]string{
		"store_name":    b.StoreName,
		"logo_url":      b.LogoURL,
		"brand_color":   b.BrandColor,
		"support_email": b.SupportEmail,
	}
	for k, v := range pairs {
		if _, err := s.DB.Exec(`INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			return err
		}
	}
	return nil
}
