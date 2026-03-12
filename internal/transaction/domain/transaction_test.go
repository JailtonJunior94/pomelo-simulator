package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestNewTransaction(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	userID := "user-1"
	cardID := "card-1"
	merchantName := "Posto 7"
	cardLastFour := "1234"
	tx, err := NewTransaction(NewTransactionParams{
		ID:                    "tx-1",
		ExternalID:            "ext-1",
		RootTransactionID:     "tx-1",
		TransactionType:       TransactionPurchase,
		OperationType:         OperationAuthorization,
		ProviderEndpoint:      "/transactions/authorizations/purchase",
		ProviderTransactionID: "provider-tx-1",
		Amount:                1000,
		Currency:              "USD",
		UserID:                &userID,
		CardID:                &cardID,
		MerchantName:          &merchantName,
		CardLastFour:          &cardLastFour,
		PayloadSent:           []byte(`{"ok":true}`),
		CreatedAt:             now,
	})
	require.NoError(t, err)
	require.Equal(t, StatusPending, tx.Status)
	require.Equal(t, now, tx.CreatedAt)
	require.Equal(t, "provider-tx-1", tx.ProviderTransactionID)
	require.Equal(t, &userID, tx.UserID)
	require.Equal(t, &cardID, tx.CardID)
	require.Equal(t, &merchantName, tx.MerchantName)
	require.Equal(t, &cardLastFour, tx.CardLastFour)
}

func TestNewTransactionDefaultsProviderTransactionIDToInternalID(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC)
	tx, err := NewTransaction(NewTransactionParams{
		ID:                "tx-1",
		ExternalID:        "ext-1",
		RootTransactionID: "tx-1",
		TransactionType:   TransactionPurchase,
		OperationType:     OperationAuthorization,
		ProviderEndpoint:  "/transactions/authorizations/purchase",
		Amount:            1000,
		Currency:          "USD",
		PayloadSent:       []byte(`{"ok":true}`),
		CreatedAt:         now,
	})
	require.NoError(t, err)
	require.Equal(t, "tx-1", tx.ProviderTransactionID)
}

func TestTransactionCanRefund(t *testing.T) {
	t.Parallel()

	base := Transaction{Amount: 1000, Status: StatusApproved}
	refunds := []Transaction{{TransactionType: TransactionRefund, Amount: 400, Status: StatusRefunded}}

	err := base.CanRefund(700, refunds)
	require.ErrorIs(t, err, ErrRefundAmountExceeded)

	require.NoError(t, base.CanRefund(600, refunds))
	require.Equal(t, StatusRefunded, base.RefundStatusAfter(600, refunds))
	require.Equal(t, StatusPartialRefunded, base.RefundStatusAfter(500, refunds))
}

func TestTransactionCanReverse(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name   string
		status Status
		err    error
	}{
		{name: "approved", status: StatusApproved},
		{name: "pending", status: StatusPending},
		{name: "declined", status: StatusDeclined},
		{name: "refunded", status: StatusRefunded, err: ErrInvalidState},
	}

	for _, tc := range testCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tx := Transaction{Status: tc.status}
			err := tx.CanReverse()
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				return
			}

			require.NoError(t, err)
		})
	}
}
