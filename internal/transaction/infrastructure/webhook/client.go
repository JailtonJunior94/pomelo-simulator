package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
)

type Config struct {
	BaseURL string
	Timeout time.Duration
}

type client struct {
	baseURL    string
	httpClient *http.Client
	o11y       observability.Provider
}

func NewClient(config Config, o11y observability.Provider) domain.WebhookClient {
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	return &client{
		baseURL: strings.TrimRight(config.BaseURL, "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
		o11y: o11y,
	}
}

func (c *client) Send(ctx context.Context, req domain.WebhookRequest) (*domain.WebhookResponse, error) {
	ctx, span := c.o11y.Start(ctx, "transaction_webhook.send")
	defer span.End()

	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+req.ProviderEndpoint, bytes.NewReader(req.Payload))
	if err != nil {
		span.RecordError(err)
		return nil, fmt.Errorf("create webhook request: %w", err)
	}

	httpRequest.Header.Set("Content-Type", "application/json")
	if req.IdempotencyKey != nil {
		httpRequest.Header.Set("Idempotency-Key", *req.IdempotencyKey)
	}

	startedAt := time.Now()
	response, err := c.httpClient.Do(httpRequest)
	duration := time.Since(startedAt)
	c.o11y.Meter().RecordHistogram("pomelo_simulator.webhook.duration_ms", float64(duration.Milliseconds()))
	if err != nil {
		span.RecordError(err)
		c.o11y.Meter().IncCounter("pomelo_simulator.webhook.error_total", 1)
		return nil, fmt.Errorf("send webhook request: %w", err)
	}

	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			span.RecordError(closeErr)
			c.o11y.Logger().Error(ctx, "Send: failed to close response body", observability.Error(closeErr))
		}
	}()

	body, err := io.ReadAll(response.Body)
	if err != nil {
		span.RecordError(err)
		return nil, fmt.Errorf("read webhook response: %w", err)
	}

	normalizedBody := normalizeBody(response.StatusCode, body)

	return &domain.WebhookResponse{
		StatusCode: response.StatusCode,
		Headers:    response.Header.Clone(),
		Body:       normalizedBody,
	}, nil
}

func normalizeBody(statusCode int, body []byte) []byte {
	if len(body) == 0 {
		return mustMarshal(map[string]any{
			"status_code": statusCode,
			"body":        nil,
		})
	}

	if json.Valid(body) {
		return body
	}

	return mustMarshal(map[string]any{
		"status_code": statusCode,
		"body":        string(body),
	})
}

func mustMarshal(value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}

	return data
}
