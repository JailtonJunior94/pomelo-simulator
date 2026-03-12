package sqlite_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	transactionsqlite "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/sqlite"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
	"github.com/stretchr/testify/require"
)

func TestRepositoryLifecycle(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	repository := transactionsqlite.NewRepository(db, observability.NewNoopProvider())
	ctx := context.Background()

	now := time.Date(2026, 3, 12, 12, 0, 0, 0, time.UTC)
	transaction := mustNewTransaction(t, now, nil, "tx-root", "tx-root", domain.TransactionPurchase, 1000, domain.StatusPending)
	require.NoError(t, repository.Create(ctx, transaction))

	found, err := repository.FindByID(ctx, "tx-root")
	require.NoError(t, err)
	require.NotNil(t, found)
	require.Equal(t, "tx-root", found.ID)
	require.Equal(t, "provider-tx-root", found.ProviderTransactionID)
	require.NotNil(t, found.UserID)
	require.Equal(t, "user-tx-root", *found.UserID)
	require.NotNil(t, found.CardID)
	require.Equal(t, "card-tx-root", *found.CardID)
	require.NotNil(t, found.MerchantName)
	require.Equal(t, "merchant-tx-root", *found.MerchantName)
	require.NotNil(t, found.CardLastFour)
	require.Equal(t, "4242", *found.CardLastFour)

	statusCode := 202
	resolvedAt := now.Add(time.Minute)
	require.NoError(t, repository.UpdateResult(ctx, domain.UpdateResultParams{
		ID:                 "tx-root",
		Status:             domain.StatusApproved,
		ResponseReceived:   []byte(`{"status":"approved"}`),
		ResponseStatusCode: &statusCode,
		ResolvedAt:         resolvedAt,
		UpdatedAt:          resolvedAt,
		AttemptCount:       1,
	}))

	found, err = repository.FindByID(ctx, "tx-root")
	require.NoError(t, err)
	require.Equal(t, domain.StatusApproved, found.Status)
	require.Equal(t, 1, found.AttemptCount)
	require.NotNil(t, found.ResponseStatusCode)
	require.Equal(t, 202, *found.ResponseStatusCode)
}

func TestRepositoryListAndChildren(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	repository := transactionsqlite.NewRepository(db, observability.NewNoopProvider())
	ctx := context.Background()
	now := time.Date(2026, 3, 12, 12, 0, 0, 0, time.UTC)

	root := mustNewTransaction(t, now, nil, "tx-root", "tx-root", domain.TransactionPurchase, 1000, domain.StatusApproved)
	childParentID := "tx-root"
	child := mustNewTransaction(t, now.Add(time.Minute), &childParentID, "tx-child", "tx-root", domain.TransactionRefund, 400, domain.StatusRefunded)

	require.NoError(t, repository.Create(ctx, root))
	require.NoError(t, repository.Create(ctx, child))

	status := domain.StatusApproved
	transactions, err := repository.List(ctx, domain.ListFilter{Status: &status})
	require.NoError(t, err)
	require.Len(t, transactions, 1)
	require.Equal(t, "tx-root", transactions[0].ID)

	children, err := repository.ListChildren(ctx, "tx-root")
	require.NoError(t, err)
	require.Len(t, children, 1)
	require.Equal(t, "tx-child", children[0].ID)
}

func TestRepositoryFindByIdempotencyKey(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	repository := transactionsqlite.NewRepository(db, observability.NewNoopProvider())
	ctx := context.Background()
	now := time.Date(2026, 3, 12, 12, 0, 0, 0, time.UTC)

	transaction := mustNewTransaction(t, now, nil, "tx-root", "tx-root", domain.TransactionPurchase, 1000, domain.StatusPending)
	require.NoError(t, repository.Create(ctx, transaction))

	found, err := repository.FindByIdempotencyKey(ctx, "idem-tx-root")
	require.NoError(t, err)
	require.NotNil(t, found)
	require.Equal(t, "tx-root", found.ID)
}

func TestRepositoryFindByIDReturnsNilWhenNotFound(t *testing.T) {
	t.Parallel()

	db := openTestDB(t)
	repository := transactionsqlite.NewRepository(db, observability.NewNoopProvider())

	transaction, err := repository.FindByID(context.Background(), "missing")
	require.NoError(t, err)
	require.Nil(t, transaction)
}

func TestBootstrapMigratesLegacySchema(t *testing.T) {
	t.Parallel()

	db, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})

	_, err = db.ExecContext(context.Background(), `
CREATE TABLE transactions (
	id TEXT PRIMARY KEY,
	external_id TEXT NOT NULL,
	parent_transaction_id TEXT NULL REFERENCES transactions(id),
	root_transaction_id TEXT NOT NULL,
	transaction_type TEXT NOT NULL,
	operation_type TEXT NOT NULL,
	provider_endpoint TEXT NOT NULL,
	amount INTEGER NOT NULL,
	currency TEXT NOT NULL,
	status TEXT NOT NULL,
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
`)
	require.NoError(t, err)

	require.NoError(t, transactionsqlite.Bootstrap(context.Background(), db))

	_, err = db.ExecContext(context.Background(), `
INSERT INTO transactions (
	id, external_id, parent_transaction_id, root_transaction_id, transaction_type, operation_type,
	provider_endpoint, amount, currency, status, payload_sent, response_received, last_error,
	idempotency_key, attempt_count, response_status_code, resolved_at, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`, "legacy-tx", "legacy-ext", nil, "legacy-tx", "purchase", "authorization", "/transactions/authorizations/purchase", 1000, "USD", "Approved", `{"ok":true}`, nil, nil, "idem-legacy", 0, nil, nil, time.Date(2026, 3, 12, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano), time.Date(2026, 3, 12, 12, 0, 0, 0, time.UTC).Format(time.RFC3339Nano))
	require.NoError(t, err)

	repository := transactionsqlite.NewRepository(db, observability.NewNoopProvider())
	transaction, err := repository.FindByID(context.Background(), "legacy-tx")
	require.NoError(t, err)
	require.NotNil(t, transaction)
	require.Equal(t, "legacy-tx", transaction.ProviderTransactionID)
}

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()

	db, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})

	require.NoError(t, transactionsqlite.Bootstrap(context.Background(), db))

	return db
}

func mustNewTransaction(
	t *testing.T,
	now time.Time,
	parentID *string,
	id string,
	rootID string,
	transactionType domain.TransactionType,
	amount int64,
	status domain.Status,
) *domain.Transaction {
	t.Helper()

	transaction, err := domain.NewTransaction(domain.NewTransactionParams{
		ID:                    id,
		ExternalID:            id + "-ext",
		ParentTransactionID:   parentID,
		RootTransactionID:     rootID,
		TransactionType:       transactionType,
		OperationType:         domain.OperationAdjustment,
		ProviderEndpoint:      "/transactions/adjustments/refund",
		ProviderTransactionID: "provider-" + id,
		Amount:                amount,
		Currency:              "USD",
		UserID:                stringPointer("user-" + id),
		CardID:                stringPointer("card-" + id),
		MerchantName:          stringPointer("merchant-" + id),
		CardLastFour:          stringPointer("4242"),
		PayloadSent:           []byte(`{"ok":true}`),
		IdempotencyKey:        stringPointer("idem-" + id),
		CreatedAt:             now,
	})
	require.NoError(t, err)
	transaction.Status = status

	return transaction
}

func stringPointer(value string) *string {
	return &value
}
