package postgres_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	transactionpostgres "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/postgres"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
	"github.com/stretchr/testify/require"
)

func TestFilePopulationRepositoryListsCardOperationBatch(t *testing.T) {
	t.Parallel()

	db := openFilePopulationDB(t)
	insertCardOperationFixtures(t, db)
	repository := transactionpostgres.NewFilePopulationRepository(db, observability.NewNoopProvider())

	firstBatch, err := repository.ListCardOperationBatch(context.Background(), 0, 2)
	require.NoError(t, err)
	require.Len(t, firstBatch, 2)
	require.EqualValues(t, 1, firstBatch[0].ID)
	require.Equal(t, "PURCHASE", firstBatch[0].OperationType)
	require.NotNil(t, firstBatch[0].Establishment)
	require.Equal(t, "Store 1", *firstBatch[0].Establishment)
	require.EqualValues(t, 2, firstBatch[1].ID)
	require.Nil(t, firstBatch[1].Establishment)

	secondBatch, err := repository.ListCardOperationBatch(context.Background(), firstBatch[1].ID, 2)
	require.NoError(t, err)
	require.Len(t, secondBatch, 1)
	require.EqualValues(t, 3, secondBatch[0].ID)
	require.Equal(t, "REFUND", secondBatch[0].OperationType)
}

func TestFilePopulationRepositoryExistsAndInsert(t *testing.T) {
	t.Parallel()

	db := openFilePopulationDB(t)
	repository := transactionpostgres.NewFilePopulationRepository(db, observability.NewNoopProvider())

	exists, err := repository.TransactionFileExists(context.Background(), "issuer-1", "PURCHASE")
	require.NoError(t, err)
	require.False(t, exists)

	err = repository.InsertTransactionFile(context.Background(), domain.TransactionFileInsertParams{
		FileName:            "/transaction_2026-03-12_mercadobitcoin_bra.csv",
		CreatedAt:           time.Date(2026, 3, 12, 15, 0, 0, 0, time.UTC),
		TransactionID:       "issuer-1",
		TransactionType:     "PURCHASE",
		CardID:              "card-1",
		UserID:              "user-1",
		Origin:              domain.PomeloFileOriginCLISimulator,
		MerchantName:        stringPointer("Store 1"),
		LocalAmount:         1000,
		TransactionAmount:   1000,
		LocalCurrency:       "BRL",
		TransactionCurrency: "BRL",
	})
	require.NoError(t, err)

	exists, err = repository.TransactionFileExists(context.Background(), "issuer-1", "PURCHASE")
	require.NoError(t, err)
	require.True(t, exists)

	presentmentExists, err := repository.PresentmentFileExists(context.Background(), "issuer-1", "PURCHASE")
	require.NoError(t, err)
	require.False(t, presentmentExists)

	dateAuthorization := time.Date(2026, 3, 12, 9, 0, 0, 0, time.UTC)
	err = repository.InsertPresentmentFile(context.Background(), domain.PresentmentFileInsertParams{
		FileName:            "/presentment_2026-03-12_mercadobitcoin_bra.csv",
		CreatedAt:           time.Date(2026, 3, 12, 15, 0, 0, 0, time.UTC),
		PublicID:            stringPointer("public-1"),
		TransactionID:       "issuer-1",
		TransactionDateTime: &dateAuthorization,
		TransactionType:     "PURCHASE",
		UserID:              "user-1",
		CardID:              "card-1",
		MerchantName:        stringPointer("Store 1"),
		TransactionAmount:   1000,
		SettlementAmount:    1000,
		DebitAmount:         1000,
		SettlementCurrency:  "BRL",
	})
	require.NoError(t, err)

	presentmentExists, err = repository.PresentmentFileExists(context.Background(), "issuer-1", "PURCHASE")
	require.NoError(t, err)
	require.True(t, presentmentExists)
}

func openFilePopulationDB(t *testing.T) *sql.DB {
	t.Helper()

	db, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})

	_, err = db.ExecContext(context.Background(), "ATTACH DATABASE ':memory:' AS public;")
	require.NoError(t, err)

	_, err = db.ExecContext(context.Background(), `
CREATE TABLE public.card_operations (
	id INTEGER PRIMARY KEY,
	created_at TIMESTAMP NOT NULL,
	updated_at TIMESTAMP NOT NULL,
	mb_account_id TEXT NOT NULL,
	card_id TEXT NOT NULL,
	date_authorization TIMESTAMP NULL,
	issuer_transaction_id TEXT NOT NULL,
	operation_type TEXT NOT NULL,
	currency_source TEXT NOT NULL,
	amount_transaction INTEGER NOT NULL,
	original_issuer_transaction_id TEXT NULL,
	created_globalid TEXT NULL
);

CREATE TABLE public.card_operations_details (
	operation_id INTEGER NOT NULL,
	establishment TEXT NULL
);

CREATE TABLE public.pomelo_transactions_files (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	file_name TEXT NOT NULL,
	created_at TIMESTAMP NOT NULL,
	transaction_id TEXT NOT NULL,
	transaction_type TEXT NOT NULL,
	card_id TEXT NOT NULL,
	user_id TEXT NOT NULL,
	origin TEXT NOT NULL,
	merchant_name TEXT NULL,
	local_amount INTEGER NOT NULL,
	transaction_amount INTEGER NOT NULL,
	local_currency TEXT NOT NULL,
	transaction_currency TEXT NOT NULL,
	original_transaction_id TEXT NULL
);

CREATE TABLE public.pomelo_presentment_files (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	file_name TEXT NOT NULL,
	created_at TIMESTAMP NOT NULL,
	public_id TEXT NULL,
	transaction_id TEXT NOT NULL,
	transaction_data_time TIMESTAMP NULL,
	transaction_type TEXT NOT NULL,
	user_id TEXT NOT NULL,
	card_id TEXT NOT NULL,
	merchant_name TEXT NULL,
	transaction_amount INTEGER NOT NULL,
	settlement_amount INTEGER NOT NULL,
	debit_amount INTEGER NOT NULL,
	settlement_currency TEXT NOT NULL
);
`)
	require.NoError(t, err)

	return db
}

func insertCardOperationFixtures(t *testing.T, db *sql.DB) {
	t.Helper()

	baseTime := time.Date(2026, 3, 12, 15, 0, 0, 0, time.UTC)
	_, err := db.ExecContext(context.Background(), `
INSERT INTO public.card_operations (
	id, created_at, updated_at, mb_account_id, card_id, date_authorization,
	issuer_transaction_id, operation_type, currency_source, amount_transaction,
	original_issuer_transaction_id, created_globalid
) VALUES
	(1, ?, ?, 'user-1', 'card-1', ?, 'issuer-1', 'PURCHASE', 'BRL', 1000, NULL, 'public-1'),
	(2, ?, ?, 'user-2', 'card-2', NULL, 'issuer-2', 'REVERSAL_PURCHASE', 'USD', 2000, 'issuer-1', NULL),
	(3, ?, ?, 'user-3', 'card-3', ?, 'issuer-3', 'REFUND', 'BRL', 3000, NULL, 'public-3');
`,
		baseTime, baseTime, baseTime,
		baseTime.Add(time.Minute), baseTime.Add(time.Minute),
		baseTime.Add(2*time.Minute), baseTime.Add(2*time.Minute), baseTime.Add(2*time.Minute),
	)
	require.NoError(t, err)

	_, err = db.ExecContext(context.Background(), `
INSERT INTO public.card_operations_details (operation_id, establishment) VALUES
	(1, 'Store 1'),
	(3, 'Store 3');
`)
	require.NoError(t, err)
}

func stringPointer(value string) *string {
	return &value
}
