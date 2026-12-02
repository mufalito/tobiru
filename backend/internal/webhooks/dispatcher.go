package webhooks

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/paymentgateway/solana-gateway/internal/crypto"
	"github.com/paymentgateway/solana-gateway/internal/db"
)

var retrySchedule = []time.Duration{
	10 * time.Second,
	30 * time.Second,
	2 * time.Minute,
	10 * time.Minute,
	30 * time.Minute,
	2 * time.Hour,
}

type EventEnvelope struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"created_at"`
	Data      any       `json:"data"`
}

type Dispatcher struct {
	store      *db.Store
	httpClient *http.Client
	logger     *slog.Logger
	notifyCh   chan struct{}
}

func NewDispatcher(store *db.Store, logger *slog.Logger) *Dispatcher {
	return &Dispatcher{
		store:      store,
		httpClient: &http.Client{Timeout: 10 * time.Second},
		logger:     logger,
		notifyCh:   make(chan struct{}, 1),
	}
}

// Emit enqueues webhook deliveries for all enabled endpoints subscribed to eventType.
func (d *Dispatcher) Emit(eventType string, data any) {
	endpoints, err := d.store.ListWebhookEndpoints(true)
	if err != nil {
		d.logger.Error("list webhook endpoints failed", "err", err)
		return
	}
	now := time.Now().UTC()
	env := EventEnvelope{
		ID:        "evt_" + uuid.NewString()[:12],
		Type:      eventType,
		CreatedAt: now,
		Data:      data,
	}
	payloadBytes, err := json.Marshal(env)
	if err != nil {
		return
	}

	enqueued := false
	for _, ep := range endpoints {
		if !matchesEvent(ep.Events, eventType) {
			continue
		}
		del := &db.WebhookDelivery{
			ID:            "whd_" + uuid.NewString()[:12],
			EndpointID:    ep.ID,
			EventID:       env.ID,
			EventType:     eventType,
			Payload:       string(payloadBytes),
			Status:        db.WebhookStatusPending,
			NextAttemptAt: now,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := d.store.CreateWebhookDelivery(del); err != nil {
			d.logger.Error("enqueue webhook delivery failed", "endpoint_id", ep.ID, "err", err)
			continue
		}
		enqueued = true
	}
	if enqueued {
		select {
		case d.notifyCh <- struct{}{}:
		default:
		}
	}
}

// SendTestEvent immediately sends a signed webhook.test event to a specific endpoint and returns the delivery record.
func (d *Dispatcher) SendTestEvent(ctx context.Context, ep *db.WebhookEndpoint) (*db.WebhookDelivery, error) {
	now := time.Now().UTC()
	env := EventEnvelope{
		ID:        "evt_" + uuid.NewString()[:12],
		Type:      "webhook.test",
		CreatedAt: now,
		Data: map[string]any{
			"message":     "Test webhook from Tobiru",
			"endpoint_id": ep.ID,
		},
	}
	payloadBytes, err := json.Marshal(env)
	if err != nil {
		return nil, err
	}
	del := &db.WebhookDelivery{
		ID:            "whd_" + uuid.NewString()[:12],
		EndpointID:    ep.ID,
		EventID:       env.ID,
		EventType:     "webhook.test",
		Payload:       string(payloadBytes),
		Status:        db.WebhookStatusPending,
		NextAttemptAt: now,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := d.store.CreateWebhookDelivery(del); err != nil {
		return nil, err
	}
	d.deliverOne(ctx, *del, ep)

	// Reload updated delivery
	deliveries, err := d.store.ListWebhookDeliveriesByEndpoint(ep.ID, 5)
	if err == nil {
		for i := range deliveries {
			if deliveries[i].ID == del.ID {
				return &deliveries[i], nil
			}
		}
	}
	return del, nil
}

func (d *Dispatcher) Run(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	d.logger.Info("webhook dispatcher started")
	for {
		select {
		case <-ctx.Done():
			d.logger.Info("webhook dispatcher stopped")
			return
		case <-d.notifyCh:
			d.processDue(ctx)
		case <-ticker.C:
			d.processDue(ctx)
		}
	}
}

func (d *Dispatcher) processDue(ctx context.Context) {
	deliveries, err := d.store.ListDueWebhookDeliveries(time.Now().UTC(), 20)
	if err != nil {
		d.logger.Error("list due webhook deliveries failed", "err", err)
		return
	}
	for _, del := range deliveries {
		ep, err := d.store.GetWebhookEndpoint(del.EndpointID)
		if err != nil || !ep.Enabled {
			continue
		}
		d.deliverOne(ctx, del, ep)
	}
}

func (d *Dispatcher) deliverOne(ctx context.Context, del db.WebhookDelivery, ep *db.WebhookEndpoint) {
	payload := []byte(del.Payload)
	sigHeader := crypto.SignWebhookPayload(ep.Secret, payload, time.Now().UTC())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.URL, bytes.NewReader(payload))
	if err != nil {
		d.markFailure(del, 0, err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Tobiru/1.0")
	req.Header.Set("X-Webhook-Signature", sigHeader)
	req.Header.Set("X-Webhook-Event", del.EventType)
	req.Header.Set("X-Webhook-Delivery-Id", del.ID)

	resp, err := d.httpClient.Do(req)
	if err != nil {
		d.markFailure(del, 0, err.Error())
		return
	}
	defer resp.Body.Close()
	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		_ = d.store.UpdateWebhookDelivery(del.ID, db.WebhookStatusDelivered, resp.StatusCode, string(bodyBytes), del.Attempts+1, time.Now().UTC())
		return
	}
	d.markFailure(del, resp.StatusCode, string(bodyBytes))
}

func (d *Dispatcher) markFailure(del db.WebhookDelivery, statusCode int, body string) {
	attempts := del.Attempts + 1
	if attempts >= len(retrySchedule) {
		_ = d.store.UpdateWebhookDelivery(del.ID, db.WebhookStatusDead, statusCode, body, attempts, time.Now().UTC())
		return
	}
	next := time.Now().UTC().Add(retrySchedule[attempts-1])
	_ = d.store.UpdateWebhookDelivery(del.ID, db.WebhookStatusFailed, statusCode, body, attempts, next)
}

func matchesEvent(subscribed []string, eventType string) bool {
	return slices.Contains(subscribed, "*") || slices.Contains(subscribed, eventType)
}
