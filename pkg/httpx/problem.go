package httpx

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
)

type Problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail"`
}

func WriteJSON(w http.ResponseWriter, status int, data any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	return json.NewEncoder(w).Encode(data)
}

func WriteProblem(w http.ResponseWriter, err error) {
	problem := MapError(err)
	_ = WriteJSON(w, problem.Status, problem)
}

func MapError(err error) Problem {
	switch {
	case errors.Is(err, domain.ErrTransactionNotFound):
		return Problem{Type: "not-found", Title: "Not Found", Status: http.StatusNotFound, Detail: "transaction not found"}
	case errors.Is(err, domain.ErrParentTransactionNotFound):
		return Problem{Type: "not-found", Title: "Not Found", Status: http.StatusNotFound, Detail: "parent transaction not found"}
	case errors.Is(err, domain.ErrInvalidState),
		errors.Is(err, domain.ErrAuthorizationAmountInvalid),
		errors.Is(err, domain.ErrRefundAmountExceeded),
		errors.Is(err, domain.ErrRefundAmountInvalid),
		errors.Is(err, domain.ErrInvalidPayload),
		errors.Is(err, domain.ErrMissingIdempotencyKey):
		return Problem{Type: "validation-error", Title: "Validation Error", Status: http.StatusBadRequest, Detail: err.Error()}
	default:
		return Problem{Type: "internal-error", Title: "Internal Server Error", Status: http.StatusInternalServerError, Detail: "internal server error"}
	}
}
