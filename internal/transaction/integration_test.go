package transaction_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"

	transactionmodule "github.com/jailtonjunior/pomelo-simulator/internal/transaction"
	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/application"
	transactioncli "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/cli"
	transactionhttp "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/http"
	transactionpostgres "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/postgres"
	transactionsqlite "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/sqlite"
	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/webhook"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
	"github.com/stretchr/testify/require"
)

func TestServicePersistsBeforeDispatchAndSupportsPartialRefunds(t *testing.T) {
	t.Parallel()

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"approved"}`))
	}))
	t.Cleanup(provider.Close)

	db := openSQLiteDB(t)
	service := newService(t, db, provider.URL)

	result, err := service.CreateAuthorization(context.Background(), application.CreateAuthorizationInput{
		AuthorizationType: "purchase",
		Amount:            1000,
		Currency:          "BRL",
	})
	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	authorization := result.Items[0]
	require.Equal(t, "Approved", string(authorization.Status))

	amount := int64(400)
	refund, err := service.CreateRefund(context.Background(), application.CreateRefundInput{
		ParentTransactionID: authorization.ID,
		Amount:              &amount,
	})
	require.NoError(t, err)
	require.Equal(t, "Refunded", string(refund.Status))

	detail, err := service.GetTransaction(context.Background(), authorization.ID)
	require.NoError(t, err)
	require.Equal(t, "PartialRefunded", string(detail.Transaction.Status))
	require.Len(t, detail.Children, 1)
}

func TestManagementHTTPAndCLIUseRealService(t *testing.T) {
	t.Parallel()

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"approved"}`))
	}))
	t.Cleanup(provider.Close)

	db := openSQLiteDB(t)
	service := newService(t, db, provider.URL)

	router := chi.NewRouter()
	transactionhttp.NewRouter(service).Register(router)

	request := httptest.NewRequest(http.MethodPost, "/transactions/authorizations/purchase", bytes.NewBufferString(`{
		"amount":1000,
		"currency":"BRL"
	}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	require.Equal(t, http.StatusAccepted, response.Code)

	var purchaseResponse struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &purchaseResponse))
	require.Len(t, purchaseResponse.Items, 1)

	output := &bytes.Buffer{}
	command := transactioncli.NewRootCommand(service, output)
	command.SetArgs([]string{"list-transactions"})
	require.NoError(t, command.Execute())
	require.Contains(t, output.String(), `"items"`)
}

func TestModuleBootstrapsSQLiteAndHTTPHandler(t *testing.T) {
	t.Parallel()

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"approved"}`))
	}))
	t.Cleanup(provider.Close)

	dbPath := filepath.Join(t.TempDir(), "module.db")
	eligiblePath := seedEligibleDatabase(t)
	module, err := transactionmodule.NewModule(context.Background(), transactionmodule.Config{
		DatabasePath:           dbPath,
		ProviderURL:            provider.URL,
		EligibleDatabaseDSN:    eligiblePath,
		EligibleDatabaseDriver: "sqlite",
	}, observability.NewNoopProvider())
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, module.Close())
	})

	request := httptest.NewRequest(http.MethodGet, "/transactions/", nil)
	response := httptest.NewRecorder()
	module.Command.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
}

func TestServiceReturnsSameBatchWhenPurchaseIdempotencyKeyRepeats(t *testing.T) {
	t.Parallel()

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"approved"}`))
	}))
	t.Cleanup(provider.Close)

	db := openSQLiteDB(t)
	service := newService(t, db, provider.URL)

	first, err := service.CreateAuthorization(context.Background(), application.CreateAuthorizationInput{
		AuthorizationType: "purchase",
		Amount:            1000,
		Currency:          "BRL",
		IdempotencyKey:    "idem-1",
	})
	require.NoError(t, err)

	second, err := service.CreateAuthorization(context.Background(), application.CreateAuthorizationInput{
		AuthorizationType: "purchase",
		Amount:            1000,
		Currency:          "BRL",
		IdempotencyKey:    "idem-1",
	})
	require.NoError(t, err)
	require.Len(t, first.Items, 1)
	require.Len(t, second.Items, 1)
	require.Equal(t, first.Items[0].ID, second.Items[0].ID)
}

func TestServiceCreatesReversalUsingOriginalContext(t *testing.T) {
	t.Parallel()

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"approved"}`))
	}))
	t.Cleanup(provider.Close)

	db := openSQLiteDB(t)
	service := newService(t, db, provider.URL)

	result, err := service.CreateAuthorization(context.Background(), application.CreateAuthorizationInput{
		AuthorizationType: "purchase",
		Amount:            1000,
		Currency:          "BRL",
	})
	require.NoError(t, err)

	reversal, err := service.CreateReversal(context.Background(), application.CreateReversalInput{
		ParentTransactionID: result.Items[0].ID,
	})
	require.NoError(t, err)
	require.Equal(t, "Reversed", string(reversal.Status))

	detail, err := service.GetTransaction(context.Background(), result.Items[0].ID)
	require.NoError(t, err)
	require.Equal(t, "Reversed", string(detail.Transaction.Status))
	require.Len(t, detail.Children, 1)
}

func TestModuleFailsWhenEligibleDatabaseDSNIsMissing(t *testing.T) {
	t.Parallel()

	module, err := transactionmodule.NewModule(context.Background(), transactionmodule.Config{
		DatabasePath: filepath.Join(t.TempDir(), "module.db"),
		ProviderURL:  "http://example.com",
	}, observability.NewNoopProvider())
	require.ErrorIs(t, err, transactionmodule.ErrEligibleDatabaseConfigMissing)
	require.Nil(t, module)
}

func TestModuleFailsWhenEligibleDatabaseCannotBeOpened(t *testing.T) {
	t.Parallel()

	module, err := transactionmodule.NewModule(context.Background(), transactionmodule.Config{
		DatabasePath:           filepath.Join(t.TempDir(), "module.db"),
		ProviderURL:            "http://example.com",
		EligibleDatabaseDSN:    "file::memory:?mode=memory",
		EligibleDatabaseDriver: "missing-driver",
	}, observability.NewNoopProvider())
	require.Error(t, err)
	require.Nil(t, module)
}

func openSQLiteDB(t *testing.T) *sql.DB {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "integration.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
		require.NoError(t, os.RemoveAll(dbPath))
	})
	require.NoError(t, transactionsqlite.Bootstrap(context.Background(), db))

	return db
}

func newService(t *testing.T, db *sql.DB, providerURL string) application.Service {
	t.Helper()

	eligibleDB := openEligibleDB(t)
	repository := transactionsqlite.NewRepository(db, observability.NewNoopProvider())
	selector := transactionpostgres.NewCustomerSelector(eligibleDB, observability.NewNoopProvider())
	client := webhook.NewClient(webhook.Config{BaseURL: providerURL}, observability.NewNoopProvider())
	filePopulationRepository := transactionpostgres.NewFilePopulationRepository(eligibleDB, observability.NewNoopProvider())
	return application.NewService(repository, filePopulationRepository, client, selector, observability.NewNoopProvider(), nil, nil, func(max int) int { return 0 })
}

func openEligibleDB(t *testing.T) *sql.DB {
	t.Helper()

	db, err := sql.Open("sqlite", seedEligibleDatabase(t))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})

	return db
}

func seedEligibleDatabase(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "eligible.db")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	defer func() {
		require.NoError(t, db.Close())
	}()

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

INSERT INTO customers (id, mb_account_id, email, status) VALUES ('customer-1', 'mb-1', 'qa@example.com', 'COMPLETE');
INSERT INTO customers_pomelo (customer_id, pomelo_id) VALUES ('customer-1', 'pomelo-1');
INSERT INTO customer_cards (customer_id, status, card_partner_id, card_last_four) VALUES ('customer-1', 'ACTIVE', 'card-1', '1111');
`)
	require.NoError(t, err)

	return path
}
