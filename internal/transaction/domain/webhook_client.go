package domain

import (
	"context"
	"net/http"
)

type WebhookRequest struct {
	ProviderEndpoint string
	Payload          []byte
	IdempotencyKey   *string
}

type WebhookResponse struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

type WebhookClient interface {
	Send(ctx context.Context, req WebhookRequest) (*WebhookResponse, error)
}
