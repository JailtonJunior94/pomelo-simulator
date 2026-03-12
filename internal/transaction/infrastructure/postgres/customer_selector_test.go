package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	transactionpostgres "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/postgres"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
	"github.com/stretchr/testify/require"
)

func TestCustomerSelectorListEligible(t *testing.T) {
	t.Parallel()

	db := openSelectorTestDB(t)
	insertEligibleFixtures(t, db)
	selector := transactionpostgres.NewCustomerSelector(db, observability.NewNoopProvider())

	customers, err := selector.ListEligible(context.Background())
	require.NoError(t, err)
	require.Len(t, customers, 1)
	require.Equal(t, "customer-1", customers[0].CustomerID)
	require.Equal(t, "pomelo-1", customers[0].PomeloID)
	require.Equal(t, "card-1", customers[0].CardPartnerID)
	require.Equal(t, "4242", customers[0].CardLastFour)
}

func TestCustomerSelectorListEligibleReturnsNotFoundWhenNoValidRowsRemain(t *testing.T) {
	t.Parallel()

	db := openSelectorTestDB(t)
	insertCustomer(t, db, "customer-1", "mb-1", "qa@example.com", "COMPLETE")
	insertPomelo(t, db, "customer-1", "")
	insertCard(t, db, "customer-1", "ACTIVE", "card-1", "1111")

	selector := transactionpostgres.NewCustomerSelector(db, observability.NewNoopProvider())
	customers, err := selector.ListEligible(context.Background())
	require.ErrorIs(t, err, domain.ErrEligibleCustomerNotFound)
	require.Nil(t, customers)
}

func TestCustomerSelectorListEligibleReturnsQueryError(t *testing.T) {
	t.Parallel()

	db := &failingDB{err: errors.New("db unavailable")}
	selector := transactionpostgres.NewCustomerSelector(db, observability.NewNoopProvider())

	customers, err := selector.ListEligible(context.Background())
	require.Error(t, err)
	require.Nil(t, customers)
	require.ErrorContains(t, err, "list eligible customers")
}

func openSelectorTestDB(t *testing.T) *sql.DB {
	t.Helper()

	db, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})

	_, err = db.ExecContext(context.Background(), `
CREATE TABLE customers (
	id TEXT PRIMARY KEY,
	mb_account_id TEXT NOT NULL,
	email TEXT NOT NULL,
	status TEXT NOT NULL
);

CREATE TABLE customers_pomelo (
	customer_id TEXT NOT NULL,
	pomelo_id TEXT NULL
);

CREATE TABLE customer_cards (
	customer_id TEXT NOT NULL,
	status TEXT NOT NULL,
	card_partner_id TEXT NULL,
	card_last_four TEXT NULL
);
`)
	require.NoError(t, err)

	return db
}

func insertEligibleFixtures(t *testing.T, db *sql.DB) {
	t.Helper()

	insertCustomer(t, db, "customer-1", "mb-1", "qa@example.com", "COMPLETE")
	insertPomelo(t, db, "customer-1", "pomelo-1")
	insertCard(t, db, "customer-1", "ACTIVE", "card-1", "4242")

	insertCustomer(t, db, "customer-2", "mb-2", "discard@example.com", "COMPLETE")
	insertPomelo(t, db, "customer-2", "")
	insertCard(t, db, "customer-2", "ACTIVE", "card-2", "1111")

	insertCustomer(t, db, "customer-3", "mb-3", "inactive@example.com", "COMPLETE")
	insertPomelo(t, db, "customer-3", "pomelo-3")
	insertCard(t, db, "customer-3", "INACTIVE", "card-3", "2222")
}

func insertCustomer(t *testing.T, db *sql.DB, id string, mbAccountID string, email string, status string) {
	t.Helper()

	_, err := db.ExecContext(context.Background(), `
INSERT INTO customers (id, mb_account_id, email, status) VALUES (?, ?, ?, ?)
`, id, mbAccountID, email, status)
	require.NoError(t, err)
}

func insertPomelo(t *testing.T, db *sql.DB, customerID string, pomeloID string) {
	t.Helper()

	var value any
	if pomeloID != "" {
		value = pomeloID
	}

	_, err := db.ExecContext(context.Background(), `
INSERT INTO customers_pomelo (customer_id, pomelo_id) VALUES (?, ?)
`, customerID, value)
	require.NoError(t, err)
}

func insertCard(t *testing.T, db *sql.DB, customerID string, status string, cardPartnerID string, cardLastFour string) {
	t.Helper()

	var partnerID any
	if cardPartnerID != "" {
		partnerID = cardPartnerID
	}

	_, err := db.ExecContext(context.Background(), `
INSERT INTO customer_cards (customer_id, status, card_partner_id, card_last_four) VALUES (?, ?, ?, ?)
`, customerID, status, partnerID, cardLastFour)
	require.NoError(t, err)
}

type failingDB struct {
	err error
}

func (f *failingDB) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, f.err
}

func (f *failingDB) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, f.err
}

func (f *failingDB) QueryRowContext(context.Context, string, ...any) *sql.Row {
	return nil
}
