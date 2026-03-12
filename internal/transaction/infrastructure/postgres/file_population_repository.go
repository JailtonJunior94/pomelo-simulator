package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	"github.com/jailtonjunior/pomelo-simulator/pkg/database"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
)

const (
	listCardOperationBatchQuery = `
SELECT
	A.id,
	A.created_at,
	A.updated_at,
	A.mb_account_id,
	A.card_id,
	A.date_authorization,
	A.issuer_transaction_id,
	A.operation_type,
	A.currency_source,
	A.amount_transaction,
	A.original_issuer_transaction_id,
	A.created_globalid,
	B.establishment
FROM public.card_operations A
LEFT JOIN public.card_operations_details B ON A.id = B.operation_id
WHERE A.id > $1
ORDER BY A.id ASC
LIMIT $2;
`
	transactionFileExistsQuery = `
SELECT 1
FROM public.pomelo_transactions_files
WHERE transaction_id = $1
  AND transaction_type = $2
  AND origin = $3
LIMIT 1;
`
	presentmentFileExistsQuery = `
SELECT 1
FROM public.pomelo_presentment_files
WHERE transaction_id = $1
  AND transaction_type = $2
LIMIT 1;
`
	insertTransactionFileQuery = `
INSERT INTO public.pomelo_transactions_files (
	file_name,
	created_at,
	transaction_id,
	transaction_type,
	card_id,
	user_id,
	origin,
	merchant_name,
	local_amount,
	transaction_amount,
	local_currency,
	transaction_currency,
	original_transaction_id
) VALUES (
	$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13
);
`
	insertPresentmentFileQuery = `
INSERT INTO public.pomelo_presentment_files (
	file_name,
	created_at,
	public_id,
	transaction_id,
	transaction_data_time,
	transaction_type,
	user_id,
	card_id,
	merchant_name,
	transaction_amount,
	settlement_amount,
	debit_amount,
	settlement_currency
) VALUES (
	$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13
);
`
)

type filePopulationRepository struct {
	db   database.DBTX
	o11y observability.Provider
}

func NewFilePopulationRepository(db database.DBTX, o11y observability.Provider) domain.FilePopulationRepository {
	return &filePopulationRepository{db: db, o11y: o11y}
}

func (r *filePopulationRepository) ListCardOperationBatch(ctx context.Context, afterID int64, limit int) ([]domain.CardOperationRecord, error) {
	ctx, span := r.o11y.Start(ctx, "transaction_postgres.list_card_operation_batch")
	defer span.End()

	rows, err := r.db.QueryContext(ctx, listCardOperationBatchQuery, afterID, limit)
	if err != nil {
		span.RecordError(err)
		r.o11y.Logger().Error(ctx, "ListCardOperationBatch: query card operations failed", observability.Error(err))
		return nil, fmt.Errorf("query card operations: %w", err)
	}

	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			span.RecordError(closeErr)
			r.o11y.Logger().Error(ctx, "ListCardOperationBatch: failed to close rows", observability.Error(closeErr))
		}
	}()

	records := make([]domain.CardOperationRecord, 0, limit)
	for rows.Next() {
		record, scanErr := scanCardOperationRecord(rows)
		if scanErr != nil {
			span.RecordError(scanErr)
			r.o11y.Logger().Error(ctx, "ListCardOperationBatch: scan card operation failed", observability.Error(scanErr))
			return nil, fmt.Errorf("scan card operation: %w", scanErr)
		}

		records = append(records, record)
	}

	if err = rows.Err(); err != nil {
		span.RecordError(err)
		r.o11y.Logger().Error(ctx, "ListCardOperationBatch: iterate card operations failed", observability.Error(err))
		return nil, fmt.Errorf("iterate card operations: %w", err)
	}

	return records, nil
}

func (r *filePopulationRepository) TransactionFileExists(ctx context.Context, transactionID, transactionType string) (bool, error) {
	return r.recordExists(ctx, transactionFileExistsQuery, transactionID, transactionType, domain.PomeloFileOriginCLISimulator)
}

func (r *filePopulationRepository) PresentmentFileExists(ctx context.Context, transactionID, transactionType string) (bool, error) {
	return r.recordExists(ctx, presentmentFileExistsQuery, transactionID, transactionType)
}

func (r *filePopulationRepository) InsertTransactionFile(ctx context.Context, params domain.TransactionFileInsertParams) error {
	ctx, span := r.o11y.Start(ctx, "transaction_postgres.insert_transaction_file")
	defer span.End()

	_, err := r.db.ExecContext(
		ctx,
		insertTransactionFileQuery,
		params.FileName,
		params.CreatedAt,
		params.TransactionID,
		params.TransactionType,
		params.CardID,
		params.UserID,
		params.Origin,
		params.MerchantName,
		params.LocalAmount,
		params.TransactionAmount,
		params.LocalCurrency,
		params.TransactionCurrency,
		params.OriginalTransactionID,
	)
	if err != nil {
		span.RecordError(err)
		r.o11y.Logger().Error(ctx, "InsertTransactionFile: insert failed", observability.Error(err))
		return fmt.Errorf("insert transaction file: %w", err)
	}

	return nil
}

func (r *filePopulationRepository) InsertPresentmentFile(ctx context.Context, params domain.PresentmentFileInsertParams) error {
	ctx, span := r.o11y.Start(ctx, "transaction_postgres.insert_presentment_file")
	defer span.End()

	_, err := r.db.ExecContext(
		ctx,
		insertPresentmentFileQuery,
		params.FileName,
		params.CreatedAt,
		params.PublicID,
		params.TransactionID,
		params.TransactionDateTime,
		params.TransactionType,
		params.UserID,
		params.CardID,
		params.MerchantName,
		params.TransactionAmount,
		params.SettlementAmount,
		params.DebitAmount,
		params.SettlementCurrency,
	)
	if err != nil {
		span.RecordError(err)
		r.o11y.Logger().Error(ctx, "InsertPresentmentFile: insert failed", observability.Error(err))
		return fmt.Errorf("insert presentment file: %w", err)
	}

	return nil
}

func (r *filePopulationRepository) recordExists(ctx context.Context, query string, args ...any) (bool, error) {
	ctx, span := r.o11y.Start(ctx, "transaction_postgres.record_exists")
	defer span.End()

	var exists int
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		span.RecordError(err)
		r.o11y.Logger().Error(ctx, "recordExists: query failed", observability.Error(err))
		return false, fmt.Errorf("query record existence: %w", err)
	}

	return true, nil
}

func scanCardOperationRecord(scanner interface{ Scan(dest ...any) error }) (domain.CardOperationRecord, error) {
	var (
		record                      domain.CardOperationRecord
		dateAuthorization           sql.NullTime
		originalIssuerTransactionID sql.NullString
		createdGlobalID             sql.NullString
		establishment               sql.NullString
	)

	err := scanner.Scan(
		&record.ID,
		&record.CreatedAt,
		&record.UpdatedAt,
		&record.MBAccountID,
		&record.CardID,
		&dateAuthorization,
		&record.IssuerTransactionID,
		&record.OperationType,
		&record.CurrencySource,
		&record.AmountTransaction,
		&originalIssuerTransactionID,
		&createdGlobalID,
		&establishment,
	)
	if err != nil {
		return domain.CardOperationRecord{}, err
	}

	if dateAuthorization.Valid {
		record.DateAuthorization = &dateAuthorization.Time
	}
	if originalIssuerTransactionID.Valid {
		record.OriginalIssuerTransactionID = &originalIssuerTransactionID.String
	}
	if createdGlobalID.Valid {
		record.CreatedGlobalID = &createdGlobalID.String
	}
	if establishment.Valid {
		record.Establishment = &establishment.String
	}

	return record, nil
}
