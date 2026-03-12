package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/application"
	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	transactionhttp "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/http"
	"github.com/stretchr/testify/require"
)

func TestRouterCreateAuthorization(t *testing.T) {
	t.Parallel()

	service := &fakeService{
		authorizationResult: &application.AuthorizationResult{
			Items: []domain.Transaction{{ID: "tx-1", Status: domain.StatusApproved}},
		},
	}
	router := chi.NewRouter()
	transactionhttp.NewRouter(service).Register(router)

	request := httptest.NewRequest(http.MethodPost, "/transactions/authorizations/purchase", bytes.NewBufferString(`{
		"amount":1000,
		"currency":"BRL",
		"merchant_name":"Posto 7"
	}`))
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	require.Equal(t, http.StatusAccepted, response.Code)
	require.Equal(t, "purchase", service.authorizationInput.AuthorizationType)

	var payload struct {
		Items []domain.Transaction `json:"items"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &payload))
	require.Len(t, payload.Items, 1)
}

func TestRouterCreateAuthorizationValidationError(t *testing.T) {
	t.Parallel()

	router := chi.NewRouter()
	transactionhttp.NewRouter(&fakeService{}).Register(router)

	request := httptest.NewRequest(http.MethodPost, "/transactions/authorizations/purchase", bytes.NewBufferString(`{"amount":0}`))
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	require.Equal(t, http.StatusBadRequest, response.Code)
}

func TestRouterGetTransactionNotFound(t *testing.T) {
	t.Parallel()

	router := chi.NewRouter()
	transactionhttp.NewRouter(&fakeService{detailErr: domain.ErrTransactionNotFound}).Register(router)

	request := httptest.NewRequest(http.MethodGet, "/transactions/missing", nil)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	require.Equal(t, http.StatusNotFound, response.Code)
}

func TestRouterListTransactions(t *testing.T) {
	t.Parallel()

	service := &fakeService{
		list: []domain.Transaction{{ID: "tx-1"}, {ID: "tx-2"}},
	}
	router := chi.NewRouter()
	transactionhttp.NewRouter(service).Register(router)

	request := httptest.NewRequest(http.MethodGet, "/transactions?status=Approved", nil)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)

	var payload struct {
		Items []domain.Transaction `json:"items"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &payload))
	require.Len(t, payload.Items, 2)
	require.NotNil(t, service.listInput.Status)
	require.Equal(t, domain.Status("Approved"), *service.listInput.Status)
}

type fakeService struct {
	transaction         *domain.Transaction
	authorizationResult *application.AuthorizationResult
	detail              *application.TransactionDetail
	list                []domain.Transaction
	detailErr           error
	listErr             error
	authorizationInput  application.CreateAuthorizationInput
	listInput           application.ListTransactionsInput
}

func (f *fakeService) CreateAuthorization(_ context.Context, input application.CreateAuthorizationInput) (*application.AuthorizationResult, error) {
	f.authorizationInput = input
	return f.authorizationResult, nil
}

func (f *fakeService) CreateAdjustment(context.Context, application.CreateAdjustmentInput) (*domain.Transaction, error) {
	return f.transaction, nil
}

func (f *fakeService) CreateNotification(context.Context, application.CreateNotificationInput) (*domain.Transaction, error) {
	return f.transaction, nil
}

func (f *fakeService) CreateRefund(context.Context, application.CreateRefundInput) (*domain.Transaction, error) {
	return f.transaction, nil
}

func (f *fakeService) CreateReversal(context.Context, application.CreateReversalInput) (*domain.Transaction, error) {
	return f.transaction, nil
}

func (f *fakeService) GetTransaction(context.Context, string) (*application.TransactionDetail, error) {
	if f.detailErr != nil {
		return nil, f.detailErr
	}
	if f.detail != nil {
		return f.detail, nil
	}
	if f.transaction == nil {
		return nil, errors.New("missing fake detail")
	}

	return &application.TransactionDetail{Transaction: f.transaction}, nil
}

func (f *fakeService) ListTransactions(_ context.Context, input application.ListTransactionsInput) ([]domain.Transaction, error) {
	f.listInput = input
	return f.list, f.listErr
}

func (f *fakeService) PopulatePomeloFiles(context.Context) (*application.PopulatePomeloFilesResult, error) {
	return nil, nil
}
