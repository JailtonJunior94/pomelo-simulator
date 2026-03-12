package domain

import (
	"context"
	"time"
)

type ListFilter struct {
	Status            *Status
	TransactionType   *TransactionType
	OperationType     *OperationType
	CreatedFrom       *time.Time
	CreatedTo         *time.Time
	RootTransactionID *string
	ExternalID        *string
}

type UpdateResultParams struct {
	ID                 string
	Status             Status
	ResponseReceived   []byte
	LastError          *string
	ResponseStatusCode *int
	ResolvedAt         time.Time
	UpdatedAt          time.Time
	AttemptCount       int
}

type TransactionRepository interface {
	Create(ctx context.Context, transaction *Transaction) error
	UpdateResult(ctx context.Context, params UpdateResultParams) error
	FindByID(ctx context.Context, id string) (*Transaction, error)
	FindByIdempotencyKey(ctx context.Context, key string) (*Transaction, error)
	List(ctx context.Context, filter ListFilter) ([]Transaction, error)
	ListChildren(ctx context.Context, parentID string) ([]Transaction, error)
}
