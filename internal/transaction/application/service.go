package application

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"time"

	"github.com/google/uuid"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
)

type Clock func() time.Time

type IDGenerator func() string

type IntGenerator func(max int) int

type Service interface {
	CreateAuthorization(ctx context.Context, input CreateAuthorizationInput) (*AuthorizationResult, error)
	CreateAdjustment(ctx context.Context, input CreateAdjustmentInput) (*domain.Transaction, error)
	CreateNotification(ctx context.Context, input CreateNotificationInput) (*domain.Transaction, error)
	CreateRefund(ctx context.Context, input CreateRefundInput) (*domain.Transaction, error)
	CreateReversal(ctx context.Context, input CreateReversalInput) (*domain.Transaction, error)
	GetTransaction(ctx context.Context, id string) (*TransactionDetail, error)
	ListTransactions(ctx context.Context, input ListTransactionsInput) ([]domain.Transaction, error)
	PopulatePomeloFiles(ctx context.Context) (*PopulatePomeloFilesResult, error)
}

type service struct {
	repository              domain.TransactionRepository
	filePopulationRepo      domain.FilePopulationRepository
	webhook                 domain.WebhookClient
	selector                domain.EligibleCustomerSelector
	o11y                    observability.Provider
	now                     Clock
	generateID              IDGenerator
	randomInt               IntGenerator
	filePopulationBatchSize int
}

func NewService(
	repository domain.TransactionRepository,
	filePopulationRepo domain.FilePopulationRepository,
	webhook domain.WebhookClient,
	selector domain.EligibleCustomerSelector,
	o11y observability.Provider,
	now Clock,
	generateID IDGenerator,
	randomInt IntGenerator,
) Service {
	if now == nil {
		now = time.Now
	}
	if generateID == nil {
		generateID = func() string { return uuid.NewString() }
	}
	if randomInt == nil {
		rng := rand.New(rand.NewSource(time.Now().UnixNano()))
		randomInt = func(max int) int {
			return rng.Intn(max)
		}
	}

	return &service{
		repository:              repository,
		filePopulationRepo:      filePopulationRepo,
		webhook:                 webhook,
		selector:                selector,
		o11y:                    o11y,
		now:                     now,
		generateID:              generateID,
		randomInt:               randomInt,
		filePopulationBatchSize: 200,
	}
}

type CreateAuthorizationInput struct {
	AuthorizationType string `json:"authorization_type"`
	Amount            int64  `json:"amount"`
	Currency          string `json:"currency"`
	MerchantName      string `json:"merchant_name"`
	ExternalID        string `json:"external_id"`
	IdempotencyKey    string `json:"idempotency_key"`
}

type CreateAdjustmentInput struct {
	AdjustmentType string         `json:"adjustment_type"`
	Amount         int64          `json:"amount"`
	Currency       string         `json:"currency"`
	ExternalID     string         `json:"external_id"`
	IdempotencyKey string         `json:"idempotency_key"`
	Transaction    map[string]any `json:"transaction"`
	Merchant       map[string]any `json:"merchant"`
	Card           map[string]any `json:"card"`
	User           map[string]any `json:"user"`
}

type CreateNotificationInput struct {
	EventID        string `json:"event_id"`
	EventDetail    any    `json:"event_detail"`
	IdempotencyKey string `json:"idempotency_key"`
	ExternalID     string `json:"external_id"`
}

type CreateRefundInput struct {
	ParentTransactionID string `json:"parent_transaction_id"`
	Amount              *int64 `json:"amount"`
	ExternalID          string `json:"external_id"`
	IdempotencyKey      string `json:"idempotency_key"`
}

type CreateReversalInput struct {
	ParentTransactionID string `json:"parent_transaction_id"`
	ExternalID          string `json:"external_id"`
	IdempotencyKey      string `json:"idempotency_key"`
}

type ListTransactionsInput struct {
	Status            *domain.Status
	TransactionType   *domain.TransactionType
	OperationType     *domain.OperationType
	CreatedFrom       *time.Time
	CreatedTo         *time.Time
	RootTransactionID *string
	ExternalID        *string
}

type TransactionDetail struct {
	Transaction *domain.Transaction  `json:"transaction"`
	Children    []domain.Transaction `json:"children"`
}

type AuthorizationResult struct {
	Items []domain.Transaction `json:"items"`
}

const (
	minAuthorizationAmount = int64(500)
	maxAuthorizationAmount = int64(500000)
)

var defaultMerchantNames = []string{"Posto 7", "Mercadinho do Pao"}

func (s *service) CreateAuthorization(ctx context.Context, input CreateAuthorizationInput) (*AuthorizationResult, error) {
	if input.AuthorizationType != string(domain.TransactionPurchase) {
		return nil, domain.ErrInvalidPayload
	}
	if input.Amount < minAuthorizationAmount || input.Amount > maxAuthorizationAmount {
		return nil, domain.ErrAuthorizationAmountInvalid
	}
	if input.Currency == "" {
		return nil, domain.ErrInvalidPayload
	}
	if s.selector == nil {
		return nil, domain.ErrEligibleCustomerNotFound
	}

	idempotencyKey := s.normalizeID(input.IdempotencyKey)
	if input.IdempotencyKey != "" {
		cached, err := s.repository.FindByIdempotencyKey(ctx, idempotencyKey)
		if err != nil {
			return nil, err
		}
		if cached != nil {
			if cached.TransactionType != domain.TransactionPurchase {
				return nil, domain.ErrInvalidIdempotencyConflict
			}

			items, err := s.repository.List(ctx, domain.ListFilter{RootTransactionID: &cached.RootTransactionID})
			if err != nil {
				return nil, err
			}

			return &AuthorizationResult{Items: items}, nil
		}
	}

	customers, err := s.selector.ListEligible(ctx)
	if err != nil {
		return nil, err
	}

	rootID := s.generateID()
	merchantName := input.MerchantName
	if merchantName == "" {
		merchantName = defaultMerchantNames[s.randomInt(len(defaultMerchantNames))]
	}

	items := make([]domain.Transaction, 0, len(customers))
	for _, customer := range customers {
		transactionID := s.generateID()
		payload, err := json.Marshal(map[string]any{
			"transaction": map[string]any{
				"id":   transactionID,
				"type": input.AuthorizationType,
			},
			"merchant": map[string]any{
				"name": merchantName,
			},
			"card": map[string]any{
				"id":        customer.CardPartnerID,
				"last_four": customer.CardLastFour,
			},
			"user": map[string]any{
				"id": customer.PomeloID,
			},
			"amount": map[string]any{
				"value":    input.Amount,
				"currency": input.Currency,
			},
		})
		if err != nil {
			return nil, fmt.Errorf("marshal authorization payload: %w", err)
		}

		transaction, err := s.createAndDispatch(ctx, createRequest{
			transactionID:         transactionID,
			rootID:                rootID,
			transactionType:       domain.TransactionPurchase,
			operationType:         domain.OperationAuthorization,
			endpoint:              "/transactions/authorizations/" + input.AuthorizationType,
			amount:                input.Amount,
			currency:              input.Currency,
			externalID:            input.ExternalID,
			idempotencyKey:        idempotencyKey,
			payload:               payload,
			successStatus:         domain.StatusApproved,
			declinedStatus:        domain.StatusDeclined,
			providerTransactionID: transactionID,
			userID:                &customer.PomeloID,
			cardID:                &customer.CardPartnerID,
			merchantName:          &merchantName,
			cardLastFour:          optionalString(customer.CardLastFour),
		})
		if err != nil {
			return nil, err
		}

		items = append(items, *transaction)
	}

	return &AuthorizationResult{Items: items}, nil
}

func (s *service) CreateAdjustment(ctx context.Context, input CreateAdjustmentInput) (*domain.Transaction, error) {
	payload, err := json.Marshal(map[string]any{
		"transaction": input.Transaction,
		"merchant":    input.Merchant,
		"card":        input.Card,
		"user":        input.User,
		"amount": map[string]any{
			"value":    input.Amount,
			"currency": input.Currency,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("marshal adjustment payload: %w", err)
	}

	return s.createAndDispatch(ctx, createRequest{
		transactionType: domain.TransactionAdjustment,
		operationType:   domain.OperationAdjustment,
		endpoint:        "/transactions/adjustments/" + input.AdjustmentType,
		amount:          input.Amount,
		currency:        input.Currency,
		externalID:      input.ExternalID,
		idempotencyKey:  input.IdempotencyKey,
		payload:         payload,
		successStatus:   domain.StatusApproved,
		declinedStatus:  domain.StatusDeclined,
	})
}

func (s *service) CreateNotification(ctx context.Context, input CreateNotificationInput) (*domain.Transaction, error) {
	payload, err := json.Marshal(map[string]any{
		"event_id":        input.EventID,
		"event_detail":    input.EventDetail,
		"idempotency_key": s.normalizeID(input.IdempotencyKey),
	})
	if err != nil {
		return nil, fmt.Errorf("marshal notification payload: %w", err)
	}

	return s.createAndDispatch(ctx, createRequest{
		transactionType: domain.TransactionNotification,
		operationType:   domain.OperationNotification,
		endpoint:        "/transactions/v1/notifications",
		amount:          1,
		currency:        "N/A",
		externalID:      input.ExternalID,
		idempotencyKey:  input.IdempotencyKey,
		payload:         payload,
		successStatus:   domain.StatusApproved,
		declinedStatus:  domain.StatusDeclined,
	})
}

func (s *service) CreateRefund(ctx context.Context, input CreateRefundInput) (*domain.Transaction, error) {
	parent, err := s.repository.FindByID(ctx, input.ParentTransactionID)
	if err != nil {
		return nil, err
	}
	if parent == nil {
		return nil, domain.ErrParentTransactionNotFound
	}
	if err = validateOriginalContext(parent); err != nil {
		return nil, err
	}

	children, err := s.repository.ListChildren(ctx, input.ParentTransactionID)
	if err != nil {
		return nil, err
	}

	amount := parent.RemainingRefundableAmount(children)
	if input.Amount != nil {
		amount = *input.Amount
	}

	if err = parent.CanRefund(amount, children); err != nil {
		return nil, err
	}

	payload, marshalErr := json.Marshal(map[string]any{
		"transaction": map[string]any{
			"parent_transaction_id": parent.ProviderTransactionID,
			"type":                  "refund",
		},
		"user": map[string]any{
			"id": *parent.UserID,
		},
		"card": map[string]any{
			"id": *parent.CardID,
		},
		"amount": map[string]any{
			"value":    amount,
			"currency": parent.Currency,
		},
	})
	if marshalErr != nil {
		return nil, fmt.Errorf("marshal refund payload: %w", marshalErr)
	}

	transaction, err := s.createAndDispatch(ctx, createRequest{
		parentID:                    &parent.ID,
		rootID:                      parent.RootTransactionID,
		transactionType:             domain.TransactionRefund,
		operationType:               domain.OperationAdjustment,
		endpoint:                    "/transactions/adjustments/refund",
		amount:                      amount,
		currency:                    parent.Currency,
		externalID:                  input.ExternalID,
		idempotencyKey:              input.IdempotencyKey,
		payload:                     payload,
		successStatus:               domain.StatusRefunded,
		declinedStatus:              domain.StatusDeclined,
		providerParentTransactionID: &parent.ProviderTransactionID,
		userID:                      parent.UserID,
		cardID:                      parent.CardID,
		merchantName:                parent.MerchantName,
		cardLastFour:                parent.CardLastFour,
	})
	if err != nil {
		return nil, err
	}

	if transaction.Status == domain.StatusRefunded {
		newParentStatus := parent.RefundStatusAfter(amount, children)
		if updateErr := s.repository.UpdateResult(ctx, domain.UpdateResultParams{
			ID:                 parent.ID,
			Status:             newParentStatus,
			ResponseReceived:   parentResponse(parent),
			LastError:          parent.LastError,
			ResponseStatusCode: parent.ResponseStatusCode,
			ResolvedAt:         resolvedTime(parent, s.now()),
			UpdatedAt:          s.now(),
			AttemptCount:       parent.AttemptCount,
		}); updateErr != nil {
			return nil, updateErr
		}
	}

	return transaction, nil
}

func (s *service) CreateReversal(ctx context.Context, input CreateReversalInput) (*domain.Transaction, error) {
	parent, err := s.repository.FindByID(ctx, input.ParentTransactionID)
	if err != nil {
		return nil, err
	}
	if parent == nil {
		return nil, domain.ErrParentTransactionNotFound
	}
	if err = validateOriginalContext(parent); err != nil {
		return nil, err
	}
	if err = parent.CanReverse(); err != nil {
		return nil, err
	}

	payload, marshalErr := json.Marshal(map[string]any{
		"transaction": map[string]any{
			"parent_transaction_id": parent.ProviderTransactionID,
			"type":                  "reversal",
		},
		"user": map[string]any{
			"id": *parent.UserID,
		},
		"card": map[string]any{
			"id": *parent.CardID,
		},
		"amount": map[string]any{
			"value":    parent.Amount,
			"currency": parent.Currency,
		},
	})
	if marshalErr != nil {
		return nil, fmt.Errorf("marshal reversal payload: %w", marshalErr)
	}

	transaction, err := s.createAndDispatch(ctx, createRequest{
		parentID:                    &parent.ID,
		rootID:                      parent.RootTransactionID,
		transactionType:             domain.TransactionReversal,
		operationType:               domain.OperationAdjustment,
		endpoint:                    "/transactions/adjustments/reversal",
		amount:                      parent.Amount,
		currency:                    parent.Currency,
		externalID:                  input.ExternalID,
		idempotencyKey:              input.IdempotencyKey,
		payload:                     payload,
		successStatus:               domain.StatusReversed,
		declinedStatus:              domain.StatusDeclined,
		providerParentTransactionID: &parent.ProviderTransactionID,
		userID:                      parent.UserID,
		cardID:                      parent.CardID,
		merchantName:                parent.MerchantName,
		cardLastFour:                parent.CardLastFour,
	})
	if err != nil {
		return nil, err
	}

	if transaction.Status == domain.StatusReversed {
		if updateErr := s.repository.UpdateResult(ctx, domain.UpdateResultParams{
			ID:                 parent.ID,
			Status:             domain.StatusReversed,
			ResponseReceived:   parentResponse(parent),
			LastError:          parent.LastError,
			ResponseStatusCode: parent.ResponseStatusCode,
			ResolvedAt:         resolvedTime(parent, s.now()),
			UpdatedAt:          s.now(),
			AttemptCount:       parent.AttemptCount,
		}); updateErr != nil {
			return nil, updateErr
		}
	}

	return transaction, nil
}

func (s *service) GetTransaction(ctx context.Context, id string) (*TransactionDetail, error) {
	transaction, err := s.repository.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if transaction == nil {
		return nil, domain.ErrTransactionNotFound
	}

	children, err := s.repository.ListChildren(ctx, id)
	if err != nil {
		return nil, err
	}

	return &TransactionDetail{
		Transaction: transaction,
		Children:    children,
	}, nil
}

func (s *service) ListTransactions(ctx context.Context, input ListTransactionsInput) ([]domain.Transaction, error) {
	return s.repository.List(ctx, domain.ListFilter(input))
}

type createRequest struct {
	transactionID               string
	parentID                    *string
	rootID                      string
	transactionType             domain.TransactionType
	operationType               domain.OperationType
	endpoint                    string
	amount                      int64
	currency                    string
	externalID                  string
	idempotencyKey              string
	payload                     []byte
	successStatus               domain.Status
	declinedStatus              domain.Status
	providerTransactionID       string
	providerParentTransactionID *string
	userID                      *string
	cardID                      *string
	merchantName                *string
	cardLastFour                *string
}

func (s *service) createAndDispatch(ctx context.Context, request createRequest) (*domain.Transaction, error) {
	ctx, span := s.o11y.Start(ctx, "transaction_application.create_and_dispatch")
	defer span.End()

	now := s.now().UTC()
	transactionID := request.transactionID
	if transactionID == "" {
		transactionID = s.generateID()
	}
	rootID := request.rootID
	if rootID == "" {
		rootID = transactionID
	}

	idempotencyKey := s.normalizeID(request.idempotencyKey)
	externalID := s.normalizeID(request.externalID)

	transaction, err := domain.NewTransaction(domain.NewTransactionParams{
		ID:                          transactionID,
		ExternalID:                  externalID,
		ParentTransactionID:         request.parentID,
		RootTransactionID:           rootID,
		TransactionType:             request.transactionType,
		OperationType:               request.operationType,
		ProviderEndpoint:            request.endpoint,
		ProviderTransactionID:       request.providerTransactionID,
		ProviderParentTransactionID: request.providerParentTransactionID,
		Amount:                      request.amount,
		Currency:                    request.currency,
		UserID:                      request.userID,
		CardID:                      request.cardID,
		MerchantName:                request.merchantName,
		CardLastFour:                request.cardLastFour,
		PayloadSent:                 request.payload,
		IdempotencyKey:              &idempotencyKey,
		CreatedAt:                   now,
	})
	if err != nil {
		return nil, err
	}

	if err = s.repository.Create(ctx, transaction); err != nil {
		span.RecordError(err)
		return nil, err
	}

	response, sendErr := s.webhook.Send(ctx, domain.WebhookRequest{
		ProviderEndpoint: request.endpoint,
		Payload:          request.payload,
		IdempotencyKey:   &idempotencyKey,
	})
	if sendErr != nil {
		span.RecordError(sendErr)
		lastError := sendErr.Error()
		errorPayload := mustMarshal(map[string]any{"error": sendErr.Error()})
		updateErr := s.repository.UpdateResult(ctx, domain.UpdateResultParams{
			ID:               transaction.ID,
			Status:           domain.StatusError,
			ResponseReceived: errorPayload,
			LastError:        &lastError,
			ResolvedAt:       s.now().UTC(),
			UpdatedAt:        s.now().UTC(),
			AttemptCount:     1,
		})
		if updateErr != nil {
			return nil, updateErr
		}
		_ = transaction.ApplyResult(domain.StatusError, errorPayload, nil, &lastError, s.now().UTC())

		return transaction, nil
	}

	finalStatus := request.declinedStatus
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		finalStatus = request.successStatus
	}

	responsePayload := normalizeResponsePayload(response.StatusCode, response.Body)
	if err = s.repository.UpdateResult(ctx, domain.UpdateResultParams{
		ID:                 transaction.ID,
		Status:             finalStatus,
		ResponseReceived:   responsePayload,
		ResponseStatusCode: &response.StatusCode,
		ResolvedAt:         s.now().UTC(),
		UpdatedAt:          s.now().UTC(),
		AttemptCount:       1,
	}); err != nil {
		span.RecordError(err)
		return nil, err
	}

	if err = transaction.ApplyResult(finalStatus, responsePayload, &response.StatusCode, nil, s.now().UTC()); err != nil {
		return nil, err
	}

	return transaction, nil
}

func (s *service) normalizeID(value string) string {
	if value != "" {
		return value
	}

	return s.generateID()
}

func normalizeResponsePayload(statusCode int, body []byte) []byte {
	if len(body) == 0 {
		return mustMarshal(map[string]any{"status_code": statusCode, "body": nil})
	}

	if json.Valid(body) {
		return body
	}

	return mustMarshal(map[string]any{"status_code": statusCode, "body": string(body)})
}

func mustMarshal(value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}

	return data
}

func parentResponse(transaction *domain.Transaction) []byte {
	if len(transaction.ResponseReceived) == 0 {
		return mustMarshal(map[string]any{"status": transaction.Status})
	}

	return transaction.ResponseReceived
}

func resolvedTime(transaction *domain.Transaction, fallback time.Time) time.Time {
	if transaction.ResolvedAt != nil {
		return *transaction.ResolvedAt
	}

	return fallback
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

func validateOriginalContext(transaction *domain.Transaction) error {
	if transaction.ProviderTransactionID == "" || transaction.UserID == nil || transaction.CardID == nil {
		return domain.ErrOriginalContextIncomplete
	}

	return nil
}
