package domain

import "context"

type EligibleCustomer struct {
	CustomerID    string
	MBAccountID   string
	Email         string
	PomeloID      string
	CardPartnerID string
	CardLastFour  string
}

type EligibleCustomerSelector interface {
	ListEligible(ctx context.Context) ([]EligibleCustomer, error)
}
