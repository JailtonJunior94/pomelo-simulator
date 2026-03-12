package domain

import "errors"

var (
	ErrInvalidState               = errors.New("invalid transaction state")
	ErrParentTransactionNotFound  = errors.New("parent transaction not found")
	ErrTransactionNotFound        = errors.New("transaction not found")
	ErrEligibleCustomerNotFound   = errors.New("eligible customer not found")
	ErrOriginalContextIncomplete  = errors.New("original transaction context is incomplete")
	ErrInvalidIdempotencyConflict = errors.New("invalid idempotency conflict")
	ErrAuthorizationAmountInvalid = errors.New("authorization amount must be between 500 and 500000")
	ErrRefundAmountExceeded       = errors.New("refund amount exceeds available balance")
	ErrRefundAmountInvalid        = errors.New("refund amount must be positive")
	ErrInvalidPayload             = errors.New("invalid payload")
	ErrMissingIdempotencyKey      = errors.New("missing idempotency key")
	ErrFilePopulationUnavailable  = errors.New("file population repository is not configured")
)
