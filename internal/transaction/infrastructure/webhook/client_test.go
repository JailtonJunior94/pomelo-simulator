package webhook_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/webhook"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
	"github.com/stretchr/testify/require"
)

func TestClientSendNormalizesResponses(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name       string
		body       string
		statusCode int
		expected   string
	}{
		{
			name:       "json body",
			body:       `{"status":"ok"}`,
			statusCode: http.StatusAccepted,
			expected:   `{"status":"ok"}`,
		},
		{
			name:       "text body",
			body:       `plain-text`,
			statusCode: http.StatusBadRequest,
			expected:   `{"body":"plain-text","status_code":400}`,
		},
		{
			name:       "empty body",
			body:       ``,
			statusCode: http.StatusNoContent,
			expected:   `{"body":null,"status_code":204}`,
		},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(server.Close)

			client := webhook.NewClient(webhook.Config{
				BaseURL: server.URL,
				Timeout: time.Second,
			}, observability.NewNoopProvider())

			response, err := client.Send(context.Background(), domain.WebhookRequest{
				ProviderEndpoint: "/transactions/authorizations/purchase",
				Payload:          []byte(`{"ok":true}`),
			})
			require.NoError(t, err)
			require.Equal(t, tc.statusCode, response.StatusCode)
			require.JSONEq(t, tc.expected, string(response.Body))
		})
	}
}

func TestClientSendTimeout(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(50 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	client := webhook.NewClient(webhook.Config{
		BaseURL: server.URL,
		Timeout: 10 * time.Millisecond,
	}, observability.NewNoopProvider())

	response, err := client.Send(context.Background(), domain.WebhookRequest{
		ProviderEndpoint: "/transactions/authorizations/purchase",
		Payload:          []byte(`{"ok":true}`),
	})
	require.Error(t, err)
	require.Nil(t, response)
}
