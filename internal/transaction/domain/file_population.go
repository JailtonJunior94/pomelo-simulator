package domain

import (
	"context"
	"time"
)

const (
	OperationTypePurchase         = "PURCHASE"
	OperationTypeReversalPurchase = "REVERSAL_PURCHASE"
	OperationTypeRefund           = "REFUND"
	PomeloFileOriginCLISimulator  = "CLI_SIMULATOR"
)

type CardOperationRecord struct {
	ID                          int64
	CreatedAt                   time.Time
	UpdatedAt                   time.Time
	MBAccountID                 string
	CardID                      string
	DateAuthorization           *time.Time
	IssuerTransactionID         string
	OperationType               string
	CurrencySource              string
	AmountTransaction           int64
	OriginalIssuerTransactionID *string
	CreatedGlobalID             *string
	Establishment               *string
}

type TransactionFileInsertParams struct {
	FileName              string
	CreatedAt             time.Time
	TransactionID         string
	TransactionType       string
	CardID                string
	UserID                string
	Origin                string
	MerchantName          *string
	LocalAmount           int64
	TransactionAmount     int64
	LocalCurrency         string
	TransactionCurrency   string
	OriginalTransactionID *string
}

type PresentmentFileInsertParams struct {
	FileName            string
	CreatedAt           time.Time
	PublicID            *string
	TransactionID       string
	TransactionDateTime *time.Time
	TransactionType     string
	UserID              string
	CardID              string
	MerchantName        *string
	TransactionAmount   int64
	SettlementAmount    int64
	DebitAmount         int64
	SettlementCurrency  string
}

type FilePopulationRepository interface {
	ListCardOperationBatch(ctx context.Context, afterID int64, limit int) ([]CardOperationRecord, error)
	TransactionFileExists(ctx context.Context, transactionID, transactionType string) (bool, error)
	PresentmentFileExists(ctx context.Context, transactionID, transactionType string) (bool, error)
	InsertTransactionFile(ctx context.Context, params TransactionFileInsertParams) error
	InsertPresentmentFile(ctx context.Context, params PresentmentFileInsertParams) error
}
