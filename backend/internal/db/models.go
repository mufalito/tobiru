package db

import "time"

const (
	InvoiceStatusPending    = "pending"
	InvoiceStatusConfirming = "confirming"
	InvoiceStatusPaid       = "paid"
	InvoiceStatusUnderpaid  = "underpaid"
	InvoiceStatusOverpaid   = "overpaid"
	InvoiceStatusExpired    = "expired"
	InvoiceStatusCancelled  = "cancelled"

	PaymentModeHybrid         = "hybrid"
	PaymentModeReference      = "reference"
	PaymentModeDepositAddress = "deposit_address"

	AmountModeFixedToken = "fixed_token"
	AmountModeFixedUSD   = "fixed_usd"
	AmountModeOpen       = "open"

	SweepStatusPending          = "pending"
	SweepStatusSubmitted        = "submitted"
	SweepStatusConfirmed        = "confirmed"
	SweepStatusFailed           = "failed"
	SweepStatusPausedNoFeePayer = "paused_no_fee_payer"

	WebhookStatusPending   = "pending"
	WebhookStatusDelivered = "delivered"
	WebhookStatusFailed    = "failed"
	WebhookStatusDead      = "dead"

	NativeSOLMint        = "SOL"
	TokenProgramSPL      = "spl"
	TokenProgramToken22  = "token_2022"
)

type Token struct {
	ID            string    `json:"id"`
	Symbol        string    `json:"symbol"`
	Name          string    `json:"name"`
	MintAddress   string    `json:"mint_address"`
	Decimals      int       `json:"decimals"`
	Network       string    `json:"network"`
	TokenProgram  string    `json:"token_program"`
	Enabled       bool      `json:"enabled"`
	PriceMint     string    `json:"price_mint"`
	FixedUSDPrice *float64  `json:"fixed_usd_price,omitempty"`
	LogoURL       string    `json:"logo_url,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

type PaymentLink struct {
	ID              string         `json:"id"`
	Slug            string         `json:"slug"`
	Title           string         `json:"title"`
	Description     string         `json:"description"`
	AmountMode      string         `json:"amount_mode"`
	AmountAtomic    int64          `json:"amount_atomic"`
	FiatAmountUSD   *float64       `json:"fiat_amount_usd,omitempty"`
	AllowedTokenIDs []string       `json:"allowed_token_ids"`
	PaymentMode     string         `json:"payment_mode"`
	Active          bool           `json:"active"`
	RedirectURL     string         `json:"redirect_url,omitempty"`
	Metadata        map[string]any `json:"metadata"`
	CreatedAt       time.Time      `json:"created_at"`
}

type Invoice struct {
	ID                string         `json:"id"`
	PaymentLinkID     *string        `json:"payment_link_id,omitempty"`
	Status            string         `json:"status"`
	PaymentMode       string         `json:"payment_mode"`
	TokenID           string         `json:"token_id"`
	Token             *Token         `json:"token,omitempty"`
	AmountExpected    int64          `json:"amount_expected"`
	AmountReceived    int64          `json:"amount_received"`
	FiatAmountUSD     *float64       `json:"fiat_amount_usd,omitempty"`
	ExchangeRateUSD   *float64       `json:"exchange_rate_usd,omitempty"`
	RecipientAddress  string         `json:"recipient_address"`
	ReferencePubkey   *string        `json:"reference_pubkey,omitempty"`
	DepositAddress    *string        `json:"deposit_address,omitempty"`
	DepositPrivkeyEnc string         `json:"-"`
	SolanaPayURL      string         `json:"solana_pay_url,omitempty"`
	Memo              string         `json:"memo,omitempty"`
	CustomerEmail     string         `json:"customer_email,omitempty"`
	RedirectURL       string         `json:"redirect_url,omitempty"`
	Metadata          map[string]any `json:"metadata"`
	ExpiresAt         time.Time      `json:"expires_at"`
	PaidAt            *time.Time     `json:"paid_at,omitempty"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
	Payments          []Payment      `json:"payments,omitempty"`
}

type Payment struct {
	ID                 string    `json:"id"`
	InvoiceID          string    `json:"invoice_id"`
	TxSignature        string    `json:"tx_signature"`
	SenderAddress      string    `json:"sender_address"`
	DestinationAddress string    `json:"destination_address"`
	TokenID            string    `json:"token_id"`
	AmountAtomic       int64     `json:"amount_atomic"`
	Slot               uint64    `json:"slot"`
	Commitment         string    `json:"commitment"`
	DetectionMethod    string    `json:"detection_method"`
	DetectedAt         time.Time `json:"detected_at"`
}

type SweepJob struct {
	ID             string    `json:"id"`
	InvoiceID      string    `json:"invoice_id"`
	DepositAddress string    `json:"deposit_address"`
	TokenID        string    `json:"token_id"`
	AmountAtomic   int64     `json:"amount_atomic"`
	Status         string    `json:"status"`
	TxSignature    string    `json:"tx_signature,omitempty"`
	Attempts       int       `json:"attempts"`
	LastError      string    `json:"last_error,omitempty"`
	NextAttemptAt  time.Time `json:"next_attempt_at"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type WebhookEndpoint struct {
	ID          string    `json:"id"`
	URL         string    `json:"url"`
	Secret      string    `json:"secret"`
	Events      []string  `json:"events"`
	Enabled     bool      `json:"enabled"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

type WebhookDelivery struct {
	ID            string    `json:"id"`
	EndpointID    string    `json:"endpoint_id"`
	EventID       string    `json:"event_id"`
	EventType     string    `json:"event_type"`
	Payload       string    `json:"payload"`
	Status        string    `json:"status"`
	HTTPStatus    int       `json:"http_status"`
	ResponseBody  string    `json:"response_body"`
	Attempts      int       `json:"attempts"`
	NextAttemptAt time.Time `json:"next_attempt_at"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type APIKey struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	KeyHash    string     `json:"-"`
	Role       string     `json:"role"`
	Active     bool       `json:"active"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

type IdempotencyRecord struct {
	Key            string
	Method         string
	Path           string
	RequestHash    string
	ResponseStatus int
	ResponseBody   string
	CreatedAt      time.Time
	ExpiresAt      time.Time
}

type DashboardStats struct {
	TotalInvoices   int              `json:"total_invoices"`
	PaidInvoices    int              `json:"paid_invoices"`
	PendingInvoices int              `json:"pending_invoices"`
	ExpiredInvoices int              `json:"expired_invoices"`
	ActiveLinks     int              `json:"active_links"`
	PendingSweeps   int              `json:"pending_sweeps"`
	VolumeByToken   []TokenVolumeRow `json:"volume_by_token"`
}

type TokenVolumeRow struct {
	TokenID      string `json:"token_id"`
	Symbol       string `json:"symbol"`
	Decimals     int    `json:"decimals"`
	TotalAtomic  int64  `json:"total_atomic"`
	PaymentCount int    `json:"payment_count"`
}

type BrandingSettings struct {
	StoreName    string `json:"store_name"`
	LogoURL      string `json:"logo_url"`
	BrandColor   string `json:"brand_color"`
	SupportEmail string `json:"support_email"`
}
