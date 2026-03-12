package http

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/application"
	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	"github.com/jailtonjunior/pomelo-simulator/pkg/httpx"
)

type Router struct {
	service application.Service
}

func NewRouter(service application.Service) *Router {
	return &Router{service: service}
}

func (r *Router) Register(router chi.Router) {
	router.Route("/transactions", func(router chi.Router) {
		router.Post("/authorizations/{type}", r.createAuthorization)
		router.Post("/adjustments/{type}", r.createAdjustment)
		router.Post("/v1/notifications", r.createNotification)
		router.Get("/", r.listTransactions)
		router.Get("/{id}", r.getTransaction)
		router.Post("/{id}/refund", r.createRefund)
		router.Post("/{id}/reversal", r.createReversal)
	})
}

type createAuthorizationRequest struct {
	Amount         int64  `json:"amount"`
	Currency       string `json:"currency"`
	MerchantName   string `json:"merchant_name"`
	ExternalID     string `json:"external_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

type createAdjustmentRequest struct {
	Amount         int64          `json:"amount"`
	Currency       string         `json:"currency"`
	ExternalID     string         `json:"external_id"`
	IdempotencyKey string         `json:"idempotency_key"`
	Transaction    map[string]any `json:"transaction"`
	Merchant       map[string]any `json:"merchant"`
	Card           map[string]any `json:"card"`
	User           map[string]any `json:"user"`
}

type createNotificationRequest struct {
	EventID        string `json:"event_id"`
	EventDetail    any    `json:"event_detail"`
	IdempotencyKey string `json:"idempotency_key"`
	ExternalID     string `json:"external_id"`
}

type createRefundRequest struct {
	Amount         *int64 `json:"amount"`
	ExternalID     string `json:"external_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

type createReversalRequest struct {
	ExternalID     string `json:"external_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

func (r *Router) createAuthorization(w http.ResponseWriter, req *http.Request) {
	var payload createAuthorizationRequest
	if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
		httpx.WriteProblem(w, domain.ErrInvalidPayload)
		return
	}
	if payload.Amount <= 0 || payload.Currency == "" {
		httpx.WriteProblem(w, domain.ErrInvalidPayload)
		return
	}

	transaction, err := r.service.CreateAuthorization(req.Context(), application.CreateAuthorizationInput{
		AuthorizationType: chi.URLParam(req, "type"),
		Amount:            payload.Amount,
		Currency:          payload.Currency,
		MerchantName:      payload.MerchantName,
		ExternalID:        payload.ExternalID,
		IdempotencyKey:    payload.IdempotencyKey,
	})
	if err != nil {
		httpx.WriteProblem(w, err)
		return
	}

	_ = httpx.WriteJSON(w, http.StatusAccepted, transaction)
}

func (r *Router) createAdjustment(w http.ResponseWriter, req *http.Request) {
	var payload createAdjustmentRequest
	if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
		httpx.WriteProblem(w, domain.ErrInvalidPayload)
		return
	}
	if payload.Amount <= 0 || payload.Currency == "" {
		httpx.WriteProblem(w, domain.ErrInvalidPayload)
		return
	}

	transaction, err := r.service.CreateAdjustment(req.Context(), application.CreateAdjustmentInput{
		AdjustmentType: chi.URLParam(req, "type"),
		Amount:         payload.Amount,
		Currency:       payload.Currency,
		ExternalID:     payload.ExternalID,
		IdempotencyKey: payload.IdempotencyKey,
		Transaction:    payload.Transaction,
		Merchant:       payload.Merchant,
		Card:           payload.Card,
		User:           payload.User,
	})
	if err != nil {
		httpx.WriteProblem(w, err)
		return
	}

	_ = httpx.WriteJSON(w, http.StatusAccepted, transaction)
}

func (r *Router) createNotification(w http.ResponseWriter, req *http.Request) {
	var payload createNotificationRequest
	if err := json.NewDecoder(req.Body).Decode(&payload); err != nil || payload.EventID == "" {
		httpx.WriteProblem(w, domain.ErrInvalidPayload)
		return
	}

	transaction, err := r.service.CreateNotification(req.Context(), application.CreateNotificationInput{
		EventID:        payload.EventID,
		EventDetail:    payload.EventDetail,
		IdempotencyKey: payload.IdempotencyKey,
		ExternalID:     payload.ExternalID,
	})
	if err != nil {
		httpx.WriteProblem(w, err)
		return
	}

	_ = httpx.WriteJSON(w, http.StatusAccepted, transaction)
}

func (r *Router) createRefund(w http.ResponseWriter, req *http.Request) {
	var payload createRefundRequest
	if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
		httpx.WriteProblem(w, domain.ErrInvalidPayload)
		return
	}

	transaction, err := r.service.CreateRefund(req.Context(), application.CreateRefundInput{
		ParentTransactionID: chi.URLParam(req, "id"),
		Amount:              payload.Amount,
		ExternalID:          payload.ExternalID,
		IdempotencyKey:      payload.IdempotencyKey,
	})
	if err != nil {
		httpx.WriteProblem(w, err)
		return
	}

	_ = httpx.WriteJSON(w, http.StatusAccepted, transaction)
}

func (r *Router) createReversal(w http.ResponseWriter, req *http.Request) {
	var payload createReversalRequest
	if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
		httpx.WriteProblem(w, domain.ErrInvalidPayload)
		return
	}

	transaction, err := r.service.CreateReversal(req.Context(), application.CreateReversalInput{
		ParentTransactionID: chi.URLParam(req, "id"),
		ExternalID:          payload.ExternalID,
		IdempotencyKey:      payload.IdempotencyKey,
	})
	if err != nil {
		httpx.WriteProblem(w, err)
		return
	}

	_ = httpx.WriteJSON(w, http.StatusAccepted, transaction)
}

func (r *Router) getTransaction(w http.ResponseWriter, req *http.Request) {
	detail, err := r.service.GetTransaction(req.Context(), chi.URLParam(req, "id"))
	if err != nil {
		httpx.WriteProblem(w, err)
		return
	}

	_ = httpx.WriteJSON(w, http.StatusOK, detail)
}

func (r *Router) listTransactions(w http.ResponseWriter, req *http.Request) {
	query := req.URL.Query()

	var filter application.ListTransactionsInput
	if rawStatus := query.Get("status"); rawStatus != "" {
		status := domain.Status(rawStatus)
		filter.Status = &status
	}
	if rawType := query.Get("transaction_type"); rawType != "" {
		transactionType := domain.TransactionType(rawType)
		filter.TransactionType = &transactionType
	}
	if rawOperation := query.Get("operation_type"); rawOperation != "" {
		operationType := domain.OperationType(rawOperation)
		filter.OperationType = &operationType
	}
	if rawFrom := query.Get("created_from"); rawFrom != "" {
		createdFrom, err := time.Parse(time.RFC3339, rawFrom)
		if err != nil {
			httpx.WriteProblem(w, domain.ErrInvalidPayload)
			return
		}
		filter.CreatedFrom = &createdFrom
	}
	if rawTo := query.Get("created_to"); rawTo != "" {
		createdTo, err := time.Parse(time.RFC3339, rawTo)
		if err != nil {
			httpx.WriteProblem(w, domain.ErrInvalidPayload)
			return
		}
		filter.CreatedTo = &createdTo
	}
	if rootID := query.Get("root_transaction_id"); rootID != "" {
		filter.RootTransactionID = &rootID
	}
	if externalID := query.Get("external_id"); externalID != "" {
		filter.ExternalID = &externalID
	}

	transactions, err := r.service.ListTransactions(req.Context(), filter)
	if err != nil {
		httpx.WriteProblem(w, err)
		return
	}

	_ = httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": transactions})
}
