package domain

import (
	"encoding/json"
	"fmt"
	"time"
)

type Status string

const (
	StatusPending         Status = "Pending"
	StatusApproved        Status = "Approved"
	StatusDeclined        Status = "Declined"
	StatusReversed        Status = "Reversed"
	StatusRefunded        Status = "Refunded"
	StatusPartialRefunded Status = "PartialRefunded"
	StatusError           Status = "Error"
)

type OperationType string

const (
	OperationAuthorization OperationType = "authorization"
	OperationAdjustment    OperationType = "adjustment"
	OperationNotification  OperationType = "notification"
)

type TransactionType string

const (
	TransactionPurchase     TransactionType = "purchase"
	TransactionRefund       TransactionType = "refund"
	TransactionReversal     TransactionType = "reversal"
	TransactionAdjustment   TransactionType = "adjustment"
	TransactionNotification TransactionType = "notification"
)

type Transaction struct {
	ID                          string
	ExternalID                  string
	ParentTransactionID         *string
	RootTransactionID           string
	TransactionType             TransactionType
	OperationType               OperationType
	ProviderEndpoint            string
	ProviderTransactionID       string
	ProviderParentTransactionID *string
	Amount                      int64
	Currency                    string
	Status                      Status
	UserID                      *string
	CardID                      *string
	MerchantName                *string
	CardLastFour                *string
	PayloadSent                 []byte
	ResponseReceived            []byte
	LastError                   *string
	IdempotencyKey              *string
	AttemptCount                int
	ResponseStatusCode          *int
	ResolvedAt                  *time.Time
	CreatedAt                   time.Time
	UpdatedAt                   time.Time
}

type NewTransactionParams struct {
	ID                          string
	ExternalID                  string
	ParentTransactionID         *string
	RootTransactionID           string
	TransactionType             TransactionType
	OperationType               OperationType
	ProviderEndpoint            string
	ProviderTransactionID       string
	ProviderParentTransactionID *string
	Amount                      int64
	Currency                    string
	UserID                      *string
	CardID                      *string
	MerchantName                *string
	CardLastFour                *string
	PayloadSent                 []byte
	IdempotencyKey              *string
	CreatedAt                   time.Time
}

func NewTransaction(params NewTransactionParams) (*Transaction, error) {
	if params.ID == "" || params.ExternalID == "" || params.RootTransactionID == "" {
		return nil, fmt.Errorf("%w: missing identifiers", ErrInvalidPayload)
	}

	if params.Amount <= 0 {
		return nil, ErrRefundAmountInvalid
	}

	if params.Currency == "" || params.ProviderEndpoint == "" {
		return nil, fmt.Errorf("%w: missing required attributes", ErrInvalidPayload)
	}

	if !json.Valid(params.PayloadSent) {
		return nil, ErrInvalidPayload
	}

	providerTransactionID := params.ProviderTransactionID
	if providerTransactionID == "" {
		providerTransactionID = params.ID
	}

	return &Transaction{
		ID:                          params.ID,
		ExternalID:                  params.ExternalID,
		ParentTransactionID:         params.ParentTransactionID,
		RootTransactionID:           params.RootTransactionID,
		TransactionType:             params.TransactionType,
		OperationType:               params.OperationType,
		ProviderEndpoint:            params.ProviderEndpoint,
		ProviderTransactionID:       providerTransactionID,
		ProviderParentTransactionID: params.ProviderParentTransactionID,
		Amount:                      params.Amount,
		Currency:                    params.Currency,
		Status:                      StatusPending,
		UserID:                      params.UserID,
		CardID:                      params.CardID,
		MerchantName:                params.MerchantName,
		CardLastFour:                params.CardLastFour,
		PayloadSent:                 append([]byte(nil), params.PayloadSent...),
		IdempotencyKey:              params.IdempotencyKey,
		CreatedAt:                   params.CreatedAt.UTC(),
		UpdatedAt:                   params.CreatedAt.UTC(),
	}, nil
}

func (t *Transaction) ApplyResult(status Status, response []byte, statusCode *int, lastErr *string, resolvedAt time.Time) error {
	if !json.Valid(response) {
		return ErrInvalidPayload
	}

	t.Status = status
	t.ResponseReceived = append([]byte(nil), response...)
	t.ResponseStatusCode = statusCode
	t.LastError = lastErr
	t.AttemptCount++
	resolvedAt = resolvedAt.UTC()
	t.ResolvedAt = &resolvedAt
	t.UpdatedAt = resolvedAt

	return nil
}

func (t *Transaction) CanReverse() error {
	switch t.Status {
	case StatusApproved, StatusPending, StatusDeclined:
		return nil
	default:
		return ErrInvalidState
	}
}

func (t *Transaction) RemainingRefundableAmount(refunds []Transaction) int64 {
	consumed := int64(0)
	for _, refund := range refunds {
		if refund.TransactionType != TransactionRefund {
			continue
		}

		if refund.Status == StatusRefunded || refund.Status == StatusPartialRefunded || refund.Status == StatusApproved {
			consumed += refund.Amount
		}
	}

	remaining := t.Amount - consumed
	if remaining < 0 {
		return 0
	}

	return remaining
}

func (t *Transaction) CanRefund(amount int64, refunds []Transaction) error {
	if t.Status != StatusApproved && t.Status != StatusPartialRefunded {
		return ErrInvalidState
	}

	if amount <= 0 {
		return ErrRefundAmountInvalid
	}

	if amount > t.RemainingRefundableAmount(refunds) {
		return ErrRefundAmountExceeded
	}

	return nil
}

func (t *Transaction) RefundStatusAfter(amount int64, refunds []Transaction) Status {
	totalRefunded := amount + (t.Amount - t.RemainingRefundableAmount(refunds))
	if totalRefunded >= t.Amount {
		return StatusRefunded
	}

	return StatusPartialRefunded
}
