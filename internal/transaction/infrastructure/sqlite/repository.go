package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	"github.com/jailtonjunior/pomelo-simulator/pkg/database"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
)

const bootstrapSQL = `
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS transactions (
	id TEXT PRIMARY KEY,
	external_id TEXT NOT NULL,
	parent_transaction_id TEXT NULL REFERENCES transactions(id),
	root_transaction_id TEXT NOT NULL,
	transaction_type TEXT NOT NULL,
	operation_type TEXT NOT NULL,
	provider_endpoint TEXT NOT NULL,
	provider_transaction_id TEXT NOT NULL,
	provider_parent_transaction_id TEXT NULL,
	amount INTEGER NOT NULL,
	currency TEXT NOT NULL,
	status TEXT NOT NULL,
	user_id TEXT NULL,
	card_id TEXT NULL,
	merchant_name TEXT NULL,
	card_last_four TEXT NULL,
	payload_sent TEXT NOT NULL,
	response_received TEXT NULL,
	last_error TEXT NULL,
	idempotency_key TEXT NULL,
	attempt_count INTEGER NOT NULL DEFAULT 0,
	response_status_code INTEGER NULL,
	resolved_at TEXT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_transactions_parent_transaction_id ON transactions(parent_transaction_id);
CREATE INDEX IF NOT EXISTS idx_transactions_root_transaction_id ON transactions(root_transaction_id);
CREATE INDEX IF NOT EXISTS idx_transactions_status_created_at ON transactions(status, created_at);
CREATE INDEX IF NOT EXISTS idx_transactions_operation_type_created_at ON transactions(operation_type, created_at);
CREATE INDEX IF NOT EXISTS idx_transactions_external_id ON transactions(external_id);
CREATE INDEX IF NOT EXISTS idx_transactions_idempotency_key ON transactions(idempotency_key);
`

type repository struct {
	db   database.DBTX
	o11y observability.Provider
}

func Bootstrap(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, bootstrapSQL); err != nil {
		return fmt.Errorf("bootstrap sqlite schema: %w", err)
	}

	for _, statement := range schemaMigrations {
		if _, err := db.ExecContext(ctx, statement); err != nil && !isDuplicateColumnError(err) {
			return fmt.Errorf("bootstrap sqlite schema migration %q: %w", statement, err)
		}
	}

	return nil
}

var schemaMigrations = []string{
	`ALTER TABLE transactions ADD COLUMN provider_transaction_id TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE transactions ADD COLUMN provider_parent_transaction_id TEXT NULL`,
	`ALTER TABLE transactions ADD COLUMN user_id TEXT NULL`,
	`ALTER TABLE transactions ADD COLUMN card_id TEXT NULL`,
	`ALTER TABLE transactions ADD COLUMN merchant_name TEXT NULL`,
	`ALTER TABLE transactions ADD COLUMN card_last_four TEXT NULL`,
	`CREATE INDEX IF NOT EXISTS idx_transactions_provider_transaction_id ON transactions(provider_transaction_id)`,
}

func NewRepository(db database.DBTX, o11y observability.Provider) domain.TransactionRepository {
	return &repository{db: db, o11y: o11y}
}

func (r *repository) Create(ctx context.Context, transaction *domain.Transaction) error {
	ctx, span := r.o11y.Start(ctx, "transaction_repository.create")
	defer span.End()

	const query = `
INSERT INTO transactions (
	id, external_id, parent_transaction_id, root_transaction_id, transaction_type, operation_type,
	provider_endpoint, provider_transaction_id, provider_parent_transaction_id, amount, currency, status,
	user_id, card_id, merchant_name, card_last_four, payload_sent, response_received, last_error,
	idempotency_key, attempt_count, response_status_code, resolved_at, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`

	_, err := r.db.ExecContext(
		ctx,
		query,
		transaction.ID,
		transaction.ExternalID,
		transaction.ParentTransactionID,
		transaction.RootTransactionID,
		string(transaction.TransactionType),
		string(transaction.OperationType),
		transaction.ProviderEndpoint,
		transaction.ProviderTransactionID,
		transaction.ProviderParentTransactionID,
		transaction.Amount,
		transaction.Currency,
		string(transaction.Status),
		transaction.UserID,
		transaction.CardID,
		transaction.MerchantName,
		transaction.CardLastFour,
		string(transaction.PayloadSent),
		nullableString(transaction.ResponseReceived),
		transaction.LastError,
		transaction.IdempotencyKey,
		transaction.AttemptCount,
		transaction.ResponseStatusCode,
		nullableTime(transaction.ResolvedAt),
		transaction.CreatedAt.Format(time.RFC3339Nano),
		transaction.UpdatedAt.Format(time.RFC3339Nano),
	)
	if err != nil {
		span.RecordError(err)
		return fmt.Errorf("create transaction: %w", err)
	}

	return nil
}

func (r *repository) UpdateResult(ctx context.Context, params domain.UpdateResultParams) error {
	ctx, span := r.o11y.Start(ctx, "transaction_repository.update_result")
	defer span.End()

	if !json.Valid(params.ResponseReceived) {
		return domain.ErrInvalidPayload
	}

	const query = `
UPDATE transactions
SET status = ?, response_received = ?, last_error = ?, response_status_code = ?,
	resolved_at = ?, updated_at = ?, attempt_count = ?
WHERE id = ?
`

	result, err := r.db.ExecContext(
		ctx,
		query,
		string(params.Status),
		string(params.ResponseReceived),
		params.LastError,
		params.ResponseStatusCode,
		params.ResolvedAt.UTC().Format(time.RFC3339Nano),
		params.UpdatedAt.UTC().Format(time.RFC3339Nano),
		params.AttemptCount,
		params.ID,
	)
	if err != nil {
		span.RecordError(err)
		return fmt.Errorf("update transaction result: %w", err)
	}

	_, err = result.RowsAffected()
	if err != nil {
		span.RecordError(err)
		return fmt.Errorf("read rows affected: %w", err)
	}

	return nil
}

func (r *repository) FindByID(ctx context.Context, id string) (*domain.Transaction, error) {
	ctx, span := r.o11y.Start(ctx, "transaction_repository.find_by_id")
	defer span.End()

	const query = `
SELECT id, external_id, parent_transaction_id, root_transaction_id, transaction_type, operation_type,
	provider_endpoint, provider_transaction_id, provider_parent_transaction_id, amount, currency, status,
	user_id, card_id, merchant_name, card_last_four, payload_sent, response_received, last_error,
	idempotency_key, attempt_count, response_status_code, resolved_at, created_at, updated_at
FROM transactions
WHERE id = ?
`

	row := r.db.QueryRowContext(ctx, query, id)
	transaction, err := scan(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}

		span.RecordError(err)
		return nil, fmt.Errorf("find transaction by id: %w", err)
	}

	return transaction, nil
}

func (r *repository) FindByIdempotencyKey(ctx context.Context, key string) (*domain.Transaction, error) {
	ctx, span := r.o11y.Start(ctx, "transaction_repository.find_by_idempotency_key")
	defer span.End()

	const query = `
SELECT id, external_id, parent_transaction_id, root_transaction_id, transaction_type, operation_type,
	provider_endpoint, provider_transaction_id, provider_parent_transaction_id, amount, currency, status,
	user_id, card_id, merchant_name, card_last_four, payload_sent, response_received, last_error,
	idempotency_key, attempt_count, response_status_code, resolved_at, created_at, updated_at
FROM transactions
WHERE idempotency_key = ?
ORDER BY created_at ASC
LIMIT 1
`

	row := r.db.QueryRowContext(ctx, query, key)
	transaction, err := scan(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}

		span.RecordError(err)
		return nil, fmt.Errorf("find transaction by idempotency key: %w", err)
	}

	return transaction, nil
}

func (r *repository) List(ctx context.Context, filter domain.ListFilter) ([]domain.Transaction, error) {
	ctx, span := r.o11y.Start(ctx, "transaction_repository.list")
	defer span.End()

	query := `
SELECT id, external_id, parent_transaction_id, root_transaction_id, transaction_type, operation_type,
	provider_endpoint, provider_transaction_id, provider_parent_transaction_id, amount, currency, status,
	user_id, card_id, merchant_name, card_last_four, payload_sent, response_received, last_error,
	idempotency_key, attempt_count, response_status_code, resolved_at, created_at, updated_at
FROM transactions
`
	clauses := make([]string, 0, 6)
	args := make([]any, 0, 6)

	if filter.Status != nil {
		clauses = append(clauses, "status = ?")
		args = append(args, string(*filter.Status))
	}
	if filter.TransactionType != nil {
		clauses = append(clauses, "transaction_type = ?")
		args = append(args, string(*filter.TransactionType))
	}
	if filter.OperationType != nil {
		clauses = append(clauses, "operation_type = ?")
		args = append(args, string(*filter.OperationType))
	}
	if filter.CreatedFrom != nil {
		clauses = append(clauses, "created_at >= ?")
		args = append(args, filter.CreatedFrom.UTC().Format(time.RFC3339Nano))
	}
	if filter.CreatedTo != nil {
		clauses = append(clauses, "created_at <= ?")
		args = append(args, filter.CreatedTo.UTC().Format(time.RFC3339Nano))
	}
	if filter.RootTransactionID != nil {
		clauses = append(clauses, "root_transaction_id = ?")
		args = append(args, *filter.RootTransactionID)
	}
	if filter.ExternalID != nil {
		clauses = append(clauses, "external_id = ?")
		args = append(args, *filter.ExternalID)
	}

	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}

	query += " ORDER BY created_at ASC"

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		span.RecordError(err)
		return nil, fmt.Errorf("list transactions: %w", err)
	}

	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			span.RecordError(closeErr)
			r.o11y.Logger().Error(ctx, "List: failed to close rows", observability.Error(closeErr))
		}
	}()

	transactions := make([]domain.Transaction, 0)
	for rows.Next() {
		transaction, scanErr := scan(rows)
		if scanErr != nil {
			span.RecordError(scanErr)
			return nil, fmt.Errorf("scan listed transaction: %w", scanErr)
		}

		transactions = append(transactions, *transaction)
	}

	if err = rows.Err(); err != nil {
		span.RecordError(err)
		return nil, fmt.Errorf("iterate listed transactions: %w", err)
	}

	return transactions, nil
}

func (r *repository) ListChildren(ctx context.Context, parentID string) ([]domain.Transaction, error) {
	ctx, span := r.o11y.Start(ctx, "transaction_repository.list_children")
	defer span.End()

	const query = `
SELECT id, external_id, parent_transaction_id, root_transaction_id, transaction_type, operation_type,
	provider_endpoint, provider_transaction_id, provider_parent_transaction_id, amount, currency, status,
	user_id, card_id, merchant_name, card_last_four, payload_sent, response_received, last_error,
	idempotency_key, attempt_count, response_status_code, resolved_at, created_at, updated_at
FROM transactions
WHERE parent_transaction_id = ?
ORDER BY created_at ASC
`

	rows, err := r.db.QueryContext(ctx, query, parentID)
	if err != nil {
		span.RecordError(err)
		return nil, fmt.Errorf("list children: %w", err)
	}

	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			span.RecordError(closeErr)
			r.o11y.Logger().Error(ctx, "ListChildren: failed to close rows", observability.Error(closeErr))
		}
	}()

	children := make([]domain.Transaction, 0)
	for rows.Next() {
		transaction, scanErr := scan(rows)
		if scanErr != nil {
			span.RecordError(scanErr)
			return nil, fmt.Errorf("scan child transaction: %w", scanErr)
		}

		children = append(children, *transaction)
	}

	if err = rows.Err(); err != nil {
		span.RecordError(err)
		return nil, fmt.Errorf("iterate child transactions: %w", err)
	}

	return children, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scan(scanner rowScanner) (*domain.Transaction, error) {
	var (
		transaction                 domain.Transaction
		parentID                    sql.NullString
		providerTransactionID       sql.NullString
		providerParentTransactionID sql.NullString
		userID                      sql.NullString
		cardID                      sql.NullString
		merchantName                sql.NullString
		cardLastFour                sql.NullString
		responseReceived            sql.NullString
		lastError                   sql.NullString
		idempotencyKey              sql.NullString
		responseStatusCode          sql.NullInt64
		resolvedAt                  sql.NullString
		createdAt                   string
		updatedAt                   string
	)

	if err := scanner.Scan(
		&transaction.ID,
		&transaction.ExternalID,
		&parentID,
		&transaction.RootTransactionID,
		&transaction.TransactionType,
		&transaction.OperationType,
		&transaction.ProviderEndpoint,
		&providerTransactionID,
		&providerParentTransactionID,
		&transaction.Amount,
		&transaction.Currency,
		&transaction.Status,
		&userID,
		&cardID,
		&merchantName,
		&cardLastFour,
		&transaction.PayloadSent,
		&responseReceived,
		&lastError,
		&idempotencyKey,
		&transaction.AttemptCount,
		&responseStatusCode,
		&resolvedAt,
		&createdAt,
		&updatedAt,
	); err != nil {
		return nil, err
	}

	if parentID.Valid {
		transaction.ParentTransactionID = &parentID.String
	}
	if providerTransactionID.Valid && providerTransactionID.String != "" {
		transaction.ProviderTransactionID = providerTransactionID.String
	} else {
		transaction.ProviderTransactionID = transaction.ID
	}
	if providerParentTransactionID.Valid {
		transaction.ProviderParentTransactionID = &providerParentTransactionID.String
	}
	if userID.Valid {
		transaction.UserID = &userID.String
	}
	if cardID.Valid {
		transaction.CardID = &cardID.String
	}
	if merchantName.Valid {
		transaction.MerchantName = &merchantName.String
	}
	if cardLastFour.Valid {
		transaction.CardLastFour = &cardLastFour.String
	}
	if responseReceived.Valid {
		transaction.ResponseReceived = []byte(responseReceived.String)
	}
	if lastError.Valid {
		transaction.LastError = &lastError.String
	}
	if idempotencyKey.Valid {
		transaction.IdempotencyKey = &idempotencyKey.String
	}
	if responseStatusCode.Valid {
		statusCode := int(responseStatusCode.Int64)
		transaction.ResponseStatusCode = &statusCode
	}
	if resolvedAt.Valid {
		parsedResolvedAt, err := time.Parse(time.RFC3339Nano, resolvedAt.String)
		if err != nil {
			return nil, err
		}
		transaction.ResolvedAt = &parsedResolvedAt
	}

	parsedCreatedAt, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, err
	}
	parsedUpdatedAt, err := time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		return nil, err
	}
	transaction.CreatedAt = parsedCreatedAt
	transaction.UpdatedAt = parsedUpdatedAt

	return &transaction, nil
}

func nullableString(value []byte) any {
	if len(value) == 0 {
		return nil
	}

	return string(value)
}

func nullableTime(value *time.Time) any {
	if value == nil {
		return nil
	}

	return value.UTC().Format(time.RFC3339Nano)
}

func isDuplicateColumnError(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "duplicate column name")
}
