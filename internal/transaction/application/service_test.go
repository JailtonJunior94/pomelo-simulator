package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/application"
	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
	"github.com/stretchr/testify/require"
)

func TestCreateAuthorizationCreatesBatchForEligibleCustomers(t *testing.T) {
	t.Parallel()

	repository := &fakeRepository{}
	webhook := &fakeWebhookClient{
		response: &domain.WebhookResponse{
			StatusCode: http.StatusAccepted,
			Body:       []byte(`{"status":"approved"}`),
		},
	}
	selector := &fakeSelector{
		customers: []domain.EligibleCustomer{
			{CustomerID: "customer-1", PomeloID: "pomelo-1", CardPartnerID: "card-1", CardLastFour: "1111"},
			{CustomerID: "customer-2", PomeloID: "pomelo-2", CardPartnerID: "card-2", CardLastFour: "2222"},
		},
	}

	service := application.NewService(
		repository,
		nil,
		webhook,
		selector,
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs("root-1", "tx-1", "ext-1", "tx-2", "ext-2"),
		func(max int) int { return 0 },
	)

	result, err := service.CreateAuthorization(context.Background(), application.CreateAuthorizationInput{
		AuthorizationType: "purchase",
		Amount:            1000,
		Currency:          "BRL",
		IdempotencyKey:    "idem-1",
	})
	require.NoError(t, err)
	require.Len(t, result.Items, 2)
	require.Equal(t, []string{"create", "update", "create", "update"}, repository.calls)
	require.Len(t, repository.created, 2)
	require.Equal(t, "root-1", repository.created[0].RootTransactionID)
	require.Equal(t, "root-1", repository.created[1].RootTransactionID)
	require.Equal(t, "tx-1", repository.created[0].ProviderTransactionID)
	require.NotNil(t, repository.created[0].UserID)
	require.Equal(t, "pomelo-1", *repository.created[0].UserID)
	require.NotNil(t, repository.created[1].CardID)
	require.Equal(t, "card-2", *repository.created[1].CardID)
	require.NotNil(t, repository.created[0].MerchantName)
	require.Equal(t, "Posto 7", *repository.created[0].MerchantName)
	require.True(t, webhook.sent)
}

func TestCreateAuthorizationReturnsIdempotentBatch(t *testing.T) {
	t.Parallel()

	rootID := "root-1"
	repository := &fakeRepository{
		findByIdempotencyKey: &domain.Transaction{
			ID:                "tx-1",
			RootTransactionID: rootID,
			TransactionType:   domain.TransactionPurchase,
		},
		listResult: []domain.Transaction{{ID: "tx-1"}, {ID: "tx-2"}},
	}

	service := application.NewService(
		repository,
		nil,
		&fakeWebhookClient{},
		&fakeSelector{},
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs(),
		func(max int) int { return 0 },
	)

	result, err := service.CreateAuthorization(context.Background(), application.CreateAuthorizationInput{
		AuthorizationType: "purchase",
		Amount:            1000,
		Currency:          "BRL",
		IdempotencyKey:    "idem-1",
	})
	require.NoError(t, err)
	require.Len(t, result.Items, 2)
	require.Equal(t, 1, repository.findByIdempotencyKeyCalls)
	require.Equal(t, 0, repository.createCalls)
}

func TestCreateAuthorizationRejectsAmountOutOfRange(t *testing.T) {
	t.Parallel()

	service := application.NewService(
		&fakeRepository{},
		nil,
		&fakeWebhookClient{},
		&fakeSelector{},
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs(),
		func(max int) int { return 0 },
	)

	result, err := service.CreateAuthorization(context.Background(), application.CreateAuthorizationInput{
		AuthorizationType: "purchase",
		Amount:            499,
		Currency:          "BRL",
	})
	require.ErrorIs(t, err, domain.ErrAuthorizationAmountInvalid)
	require.Nil(t, result)
}

func TestCreateAuthorizationStopsOnPersistenceFailure(t *testing.T) {
	t.Parallel()

	repository := &fakeRepository{createErr: errors.New("db down")}
	webhook := &fakeWebhookClient{}
	selector := &fakeSelector{
		customers: []domain.EligibleCustomer{{CustomerID: "customer-1", PomeloID: "pomelo-1", CardPartnerID: "card-1"}},
	}
	service := application.NewService(
		repository,
		nil,
		webhook,
		selector,
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs("root-1", "tx-1", "ext-1"),
		func(max int) int { return 0 },
	)

	result, err := service.CreateAuthorization(context.Background(), application.CreateAuthorizationInput{
		AuthorizationType: "purchase",
		Amount:            1000,
		Currency:          "BRL",
		IdempotencyKey:    "idem-1",
	})
	require.Error(t, err)
	require.Nil(t, result)
	require.False(t, webhook.sent)
}

func TestCreateRefundValidatesAvailableBalance(t *testing.T) {
	t.Parallel()

	parent := approvedParentTransaction(t)
	repository := &fakeRepository{
		findByID: parent,
		children: []domain.Transaction{
			{
				TransactionType: domain.TransactionRefund,
				Amount:          500,
				Status:          domain.StatusRefunded,
			},
		},
	}

	service := application.NewService(
		repository,
		nil,
		&fakeWebhookClient{},
		&fakeSelector{},
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs("tx-refund"),
		func(max int) int { return 0 },
	)
	amount := int64(600)
	transaction, err := service.CreateRefund(context.Background(), application.CreateRefundInput{
		ParentTransactionID: parent.ID,
		Amount:              &amount,
	})
	require.ErrorIs(t, err, domain.ErrRefundAmountExceeded)
	require.Nil(t, transaction)
}

func TestCreateRefundUsesOriginalContext(t *testing.T) {
	t.Parallel()

	parent := approvedParentTransaction(t)
	webhook := &fakeWebhookClient{
		response: &domain.WebhookResponse{
			StatusCode: http.StatusAccepted,
			Body:       []byte(`{"status":"approved"}`),
		},
	}
	repository := &fakeRepository{findByID: parent}
	service := application.NewService(
		repository,
		nil,
		webhook,
		&fakeSelector{},
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs("tx-refund", "ext-refund", "idem-refund"),
		func(max int) int { return 0 },
	)

	amount := int64(300)
	transaction, err := service.CreateRefund(context.Background(), application.CreateRefundInput{
		ParentTransactionID: parent.ID,
		Amount:              &amount,
	})
	require.NoError(t, err)
	require.Equal(t, domain.StatusRefunded, transaction.Status)
	require.NotNil(t, repository.created[0].ProviderParentTransactionID)
	require.Equal(t, "provider-parent-1", *repository.created[0].ProviderParentTransactionID)

	var payload map[string]any
	require.NoError(t, json.Unmarshal(webhook.request.Payload, &payload))
	require.Equal(t, "provider-parent-1", payload["transaction"].(map[string]any)["parent_transaction_id"])
	require.Equal(t, "pomelo-parent-1", payload["user"].(map[string]any)["id"])
	require.Equal(t, "card-parent-1", payload["card"].(map[string]any)["id"])
}

func TestCreateReversalUsesOriginalContext(t *testing.T) {
	t.Parallel()

	parent := approvedParentTransaction(t)
	webhook := &fakeWebhookClient{
		response: &domain.WebhookResponse{
			StatusCode: http.StatusAccepted,
			Body:       []byte(`{"status":"approved"}`),
		},
	}
	repository := &fakeRepository{findByID: parent}
	service := application.NewService(
		repository,
		nil,
		webhook,
		&fakeSelector{},
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs("tx-reversal", "ext-reversal", "idem-reversal"),
		func(max int) int { return 0 },
	)

	transaction, err := service.CreateReversal(context.Background(), application.CreateReversalInput{
		ParentTransactionID: parent.ID,
	})
	require.NoError(t, err)
	require.Equal(t, domain.StatusReversed, transaction.Status)

	var payload map[string]any
	require.NoError(t, json.Unmarshal(webhook.request.Payload, &payload))
	require.Equal(t, "provider-parent-1", payload["transaction"].(map[string]any)["parent_transaction_id"])
}

func TestCreateRefundRejectsIncompleteOriginalContext(t *testing.T) {
	t.Parallel()

	parent := approvedParentTransaction(t)
	parent.UserID = nil
	repository := &fakeRepository{findByID: parent}
	service := application.NewService(
		repository,
		nil,
		&fakeWebhookClient{},
		&fakeSelector{},
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs(),
		func(max int) int { return 0 },
	)

	transaction, err := service.CreateRefund(context.Background(), application.CreateRefundInput{
		ParentTransactionID: parent.ID,
	})
	require.ErrorIs(t, err, domain.ErrOriginalContextIncomplete)
	require.Nil(t, transaction)
}

func TestCreateNotificationGeneratesIdempotencyKey(t *testing.T) {
	t.Parallel()

	repository := &fakeRepository{}
	webhook := &fakeWebhookClient{
		response: &domain.WebhookResponse{
			StatusCode: http.StatusOK,
			Body:       []byte(`{"status":"received"}`),
		},
	}
	service := application.NewService(
		repository,
		nil,
		webhook,
		&fakeSelector{},
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs("tx-1", "ext-1", "idem-generated"),
		func(max int) int { return 0 },
	)

	transaction, err := service.CreateNotification(context.Background(), application.CreateNotificationInput{
		EventID:     "event-1",
		EventDetail: map[string]any{"state": "approved"},
	})
	require.NoError(t, err)
	require.NotNil(t, transaction.IdempotencyKey)
	require.Equal(t, "idem-generated", *transaction.IdempotencyKey)
}

func TestPopulatePomeloFilesRoutesOperationsAndCountsCreatedRows(t *testing.T) {
	t.Parallel()

	authorizedAt := time.Date(2026, 3, 11, 10, 0, 0, 0, time.UTC)
	fileRepository := &fakeFilePopulationRepository{
		batches: [][]domain.CardOperationRecord{
			{
				{
					ID:                  1,
					CreatedAt:           fixedClock()(),
					UpdatedAt:           fixedClock()(),
					MBAccountID:         "user-1",
					CardID:              "card-1",
					DateAuthorization:   &authorizedAt,
					IssuerTransactionID: "issuer-1",
					OperationType:       domain.OperationTypePurchase,
					CurrencySource:      "BRL",
					AmountTransaction:   1000,
					CreatedGlobalID:     stringPointer("public-1"),
					Establishment:       stringPointer("store-1"),
				},
				{
					ID:                  2,
					CreatedAt:           fixedClock()(),
					UpdatedAt:           fixedClock()(),
					MBAccountID:         "user-2",
					CardID:              "card-2",
					IssuerTransactionID: "issuer-2",
					OperationType:       domain.OperationTypeReversalPurchase,
					CurrencySource:      "BRL",
					AmountTransaction:   2000,
				},
				{
					ID:                  3,
					CreatedAt:           fixedClock()(),
					UpdatedAt:           fixedClock()(),
					MBAccountID:         "user-3",
					CardID:              "card-3",
					IssuerTransactionID: "issuer-3",
					OperationType:       domain.OperationTypeRefund,
					CurrencySource:      "BRL",
					AmountTransaction:   3000,
				},
				{
					ID:                  4,
					CreatedAt:           fixedClock()(),
					UpdatedAt:           fixedClock()(),
					MBAccountID:         "user-4",
					CardID:              "card-4",
					IssuerTransactionID: "issuer-4",
					OperationType:       "BALANCE_INQUIRY",
					CurrencySource:      "BRL",
					AmountTransaction:   4000,
				},
			},
		},
	}

	service := application.NewService(
		&fakeRepository{},
		fileRepository,
		&fakeWebhookClient{},
		&fakeSelector{},
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs(),
		func(max int) int { return 0 },
	)

	result, err := service.PopulatePomeloFiles(context.Background())
	require.NoError(t, err)
	require.Equal(t, &application.PopulatePomeloFilesResult{
		TotalProcessed:      4,
		TransactionsCreated: 2,
		PresentmentsCreated: 2,
	}, result)
	require.Len(t, fileRepository.insertedTransactions, 2)
	require.Len(t, fileRepository.insertedPresentments, 2)
	require.Equal(t, "/transaction_2026-03-12_mercadobitcoin_bra.csv", fileRepository.insertedTransactions[0].FileName)
	require.Equal(t, "/presentment_2026-03-12_mercadobitcoin_bra.csv", fileRepository.insertedPresentments[0].FileName)
	require.Equal(t, domain.PomeloFileOriginCLISimulator, fileRepository.insertedTransactions[0].Origin)
}

func TestPopulatePomeloFilesSkipsExistingRows(t *testing.T) {
	t.Parallel()

	fileRepository := &fakeFilePopulationRepository{
		batches: [][]domain.CardOperationRecord{
			{
				{
					ID:                  10,
					CreatedAt:           fixedClock()(),
					UpdatedAt:           fixedClock()(),
					MBAccountID:         "user-1",
					CardID:              "card-1",
					IssuerTransactionID: "issuer-1",
					OperationType:       domain.OperationTypePurchase,
					CurrencySource:      "BRL",
					AmountTransaction:   1000,
				},
			},
		},
		transactionExists: map[string]bool{"issuer-1|PURCHASE": true},
		presentmentExists: map[string]bool{"issuer-1|PURCHASE": true},
	}

	service := application.NewService(
		&fakeRepository{},
		fileRepository,
		&fakeWebhookClient{},
		&fakeSelector{},
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs(),
		func(max int) int { return 0 },
	)

	result, err := service.PopulatePomeloFiles(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, result.TotalProcessed)
	require.Zero(t, result.TransactionsCreated)
	require.Zero(t, result.PresentmentsCreated)
	require.Empty(t, fileRepository.insertedTransactions)
	require.Empty(t, fileRepository.insertedPresentments)
}

func TestPopulatePomeloFilesStopsOnFirstError(t *testing.T) {
	t.Parallel()

	fileRepository := &fakeFilePopulationRepository{
		batches: [][]domain.CardOperationRecord{
			{
				{
					ID:                  1,
					CreatedAt:           fixedClock()(),
					UpdatedAt:           fixedClock()(),
					MBAccountID:         "user-1",
					CardID:              "card-1",
					IssuerTransactionID: "issuer-1",
					OperationType:       domain.OperationTypePurchase,
					CurrencySource:      "BRL",
					AmountTransaction:   1000,
				},
				{
					ID:                  2,
					CreatedAt:           fixedClock()(),
					UpdatedAt:           fixedClock()(),
					MBAccountID:         "user-2",
					CardID:              "card-2",
					IssuerTransactionID: "issuer-2",
					OperationType:       domain.OperationTypeRefund,
					CurrencySource:      "BRL",
					AmountTransaction:   2000,
				},
			},
		},
		insertPresentmentErr: errors.New("insert failed"),
	}

	service := application.NewService(
		&fakeRepository{},
		fileRepository,
		&fakeWebhookClient{},
		&fakeSelector{},
		observability.NewNoopProvider(),
		fixedClock(),
		sequenceIDs(),
		func(max int) int { return 0 },
	)

	result, err := service.PopulatePomeloFiles(context.Background())
	require.ErrorContains(t, err, "insert presentment file")
	require.Nil(t, result)
	require.Len(t, fileRepository.insertedTransactions, 1)
	require.Len(t, fileRepository.insertedPresentments, 0)
}

type fakeRepository struct {
	createErr                 error
	findByID                  *domain.Transaction
	findByIdempotencyKey      *domain.Transaction
	children                  []domain.Transaction
	listResult                []domain.Transaction
	calls                     []string
	created                   []*domain.Transaction
	createCalls               int
	findByIdempotencyKeyCalls int
}

func (f *fakeRepository) Create(_ context.Context, transaction *domain.Transaction) error {
	f.calls = append(f.calls, "create")
	f.createCalls++
	if f.createErr != nil {
		return f.createErr
	}

	copyTransaction := *transaction
	f.created = append(f.created, &copyTransaction)
	f.findByID = transaction

	return nil
}

func (f *fakeRepository) UpdateResult(_ context.Context, params domain.UpdateResultParams) error {
	f.calls = append(f.calls, "update")
	for _, transaction := range f.created {
		if transaction.ID == params.ID {
			transaction.Status = params.Status
			transaction.ResponseReceived = params.ResponseReceived
			transaction.ResponseStatusCode = params.ResponseStatusCode
			transaction.AttemptCount = params.AttemptCount
		}
	}
	if f.findByID != nil && f.findByID.ID == params.ID {
		f.findByID.Status = params.Status
		f.findByID.ResponseReceived = params.ResponseReceived
		f.findByID.ResponseStatusCode = params.ResponseStatusCode
		f.findByID.AttemptCount = params.AttemptCount
	}

	return nil
}

func (f *fakeRepository) FindByID(_ context.Context, _ string) (*domain.Transaction, error) {
	return f.findByID, nil
}

func (f *fakeRepository) FindByIdempotencyKey(_ context.Context, _ string) (*domain.Transaction, error) {
	f.findByIdempotencyKeyCalls++
	return f.findByIdempotencyKey, nil
}

func (f *fakeRepository) List(_ context.Context, _ domain.ListFilter) ([]domain.Transaction, error) {
	return f.listResult, nil
}

func (f *fakeRepository) ListChildren(_ context.Context, _ string) ([]domain.Transaction, error) {
	return f.children, nil
}

type fakeSelector struct {
	customers []domain.EligibleCustomer
	err       error
}

type fakeFilePopulationRepository struct {
	batches              [][]domain.CardOperationRecord
	batchIndex           int
	transactionExists    map[string]bool
	presentmentExists    map[string]bool
	insertTransactionErr error
	insertPresentmentErr error
	insertedTransactions []domain.TransactionFileInsertParams
	insertedPresentments []domain.PresentmentFileInsertParams
}

func (f *fakeFilePopulationRepository) ListCardOperationBatch(_ context.Context, _ int64, _ int) ([]domain.CardOperationRecord, error) {
	if f.batchIndex >= len(f.batches) {
		return nil, nil
	}

	batch := f.batches[f.batchIndex]
	f.batchIndex++
	return batch, nil
}

func (f *fakeFilePopulationRepository) TransactionFileExists(_ context.Context, transactionID, transactionType string) (bool, error) {
	return f.transactionExists[transactionID+"|"+transactionType], nil
}

func (f *fakeFilePopulationRepository) PresentmentFileExists(_ context.Context, transactionID, transactionType string) (bool, error) {
	return f.presentmentExists[transactionID+"|"+transactionType], nil
}

func (f *fakeFilePopulationRepository) InsertTransactionFile(_ context.Context, params domain.TransactionFileInsertParams) error {
	if f.insertTransactionErr != nil {
		return f.insertTransactionErr
	}

	f.insertedTransactions = append(f.insertedTransactions, params)
	return nil
}

func (f *fakeFilePopulationRepository) InsertPresentmentFile(_ context.Context, params domain.PresentmentFileInsertParams) error {
	if f.insertPresentmentErr != nil {
		return f.insertPresentmentErr
	}

	f.insertedPresentments = append(f.insertedPresentments, params)
	return nil
}

func (f *fakeSelector) ListEligible(context.Context) ([]domain.EligibleCustomer, error) {
	if f.err != nil {
		return nil, f.err
	}

	return f.customers, nil
}

type fakeWebhookClient struct {
	response *domain.WebhookResponse
	err      error
	sent     bool
	request  domain.WebhookRequest
}

func (f *fakeWebhookClient) Send(_ context.Context, request domain.WebhookRequest) (*domain.WebhookResponse, error) {
	f.sent = true
	f.request = request
	return f.response, f.err
}

func fixedClock() application.Clock {
	return func() time.Time {
		return time.Date(2026, 3, 12, 15, 0, 0, 0, time.UTC)
	}
}

func sequenceIDs(ids ...string) application.IDGenerator {
	index := 0
	return func() string {
		if len(ids) == 0 {
			return "generated-id"
		}
		if index >= len(ids) {
			return ids[len(ids)-1]
		}
		value := ids[index]
		index++
		return value
	}
}

func approvedParentTransaction(t *testing.T) *domain.Transaction {
	t.Helper()

	userID := "pomelo-parent-1"
	cardID := "card-parent-1"
	merchantName := "Posto 7"
	cardLastFour := "1111"

	transaction, err := domain.NewTransaction(domain.NewTransactionParams{
		ID:                    "parent-1",
		ExternalID:            "external-parent-1",
		RootTransactionID:     "parent-1",
		TransactionType:       domain.TransactionPurchase,
		OperationType:         domain.OperationAuthorization,
		ProviderEndpoint:      "/transactions/authorizations/purchase",
		ProviderTransactionID: "provider-parent-1",
		Amount:                1000,
		Currency:              "USD",
		UserID:                &userID,
		CardID:                &cardID,
		MerchantName:          &merchantName,
		CardLastFour:          &cardLastFour,
		PayloadSent:           []byte(`{"ok":true}`),
		CreatedAt:             time.Date(2026, 3, 12, 15, 0, 0, 0, time.UTC),
	})
	require.NoError(t, err)
	transaction.Status = domain.StatusApproved

	return transaction
}

func stringPointer(value string) *string {
	return &value
}
