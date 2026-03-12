package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	"github.com/jailtonjunior/pomelo-simulator/pkg/database"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
)

const listEligibleQuery = `
select
	c.id,
	c.mb_account_id,
	c.email,
	cp.pomelo_id,
	cc.card_partner_id,
	cc.card_last_four
from customers c
left join customers_pomelo cp on c.id = cp.customer_id
left join customer_cards cc on c.id = cc.customer_id
where c.status = 'COMPLETE'
	and cc.status = 'ACTIVE'
`

type customerSelector struct {
	db   database.DBTX
	o11y observability.Provider
}

func NewCustomerSelector(db database.DBTX, o11y observability.Provider) domain.EligibleCustomerSelector {
	return &customerSelector{db: db, o11y: o11y}
}

func (s *customerSelector) ListEligible(ctx context.Context) ([]domain.EligibleCustomer, error) {
	startedAt := time.Now()
	ctx, span := s.o11y.Start(
		ctx,
		"transaction_postgres.list_eligible_customers",
		observability.String("layer", "infrastructure"),
		observability.String("entity", "transaction"),
	)
	defer span.End()

	rows, err := s.db.QueryContext(ctx, listEligibleQuery)
	if err != nil {
		span.RecordError(err)
		s.o11y.Logger().Error(ctx, "ListEligible: query eligible customers failed", observability.Error(err))
		s.o11y.Meter().IncCounter("pomelo_simulator.transaction.list_eligible.errors", 1)
		return nil, fmt.Errorf("list eligible customers: %w", err)
	}

	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			span.RecordError(closeErr)
			s.o11y.Logger().Error(ctx, "ListEligible: failed to close rows", observability.Error(closeErr))
		}
	}()

	customers := make([]domain.EligibleCustomer, 0)
	discarded := int64(0)

	for rows.Next() {
		customer, scanErr := scanEligibleCustomer(rows)
		if scanErr != nil {
			span.RecordError(scanErr)
			s.o11y.Logger().Error(ctx, "ListEligible: scan eligible customer failed", observability.Error(scanErr))
			s.o11y.Meter().IncCounter("pomelo_simulator.transaction.list_eligible.errors", 1)
			return nil, fmt.Errorf("scan eligible customer: %w", scanErr)
		}

		if customer == nil {
			discarded++
			continue
		}

		customers = append(customers, *customer)
	}

	if err = rows.Err(); err != nil {
		span.RecordError(err)
		s.o11y.Logger().Error(ctx, "ListEligible: iterate eligible customers failed", observability.Error(err))
		s.o11y.Meter().IncCounter("pomelo_simulator.transaction.list_eligible.errors", 1)
		return nil, fmt.Errorf("iterate eligible customers: %w", err)
	}

	duration := time.Since(startedAt).Seconds()
	s.o11y.Meter().RecordHistogram("pomelo_simulator.transaction.list_eligible.duration_seconds", duration)
	s.o11y.Meter().IncCounter("pomelo_simulator.transaction.list_eligible.discarded", discarded)
	s.o11y.Meter().IncCounter("pomelo_simulator.transaction.list_eligible.returned", int64(len(customers)))

	if len(customers) == 0 {
		err = domain.ErrEligibleCustomerNotFound
		span.RecordError(err)
		s.o11y.Logger().Info(
			ctx,
			"ListEligible: no eligible customers found",
			observability.Int("discarded_rows", int(discarded)),
		)
		return nil, err
	}

	s.o11y.Logger().Info(
		ctx,
		"ListEligible: eligible customers loaded",
		observability.Int("eligible_count", len(customers)),
		observability.Int("discarded_rows", int(discarded)),
	)

	return customers, nil
}

func scanEligibleCustomer(scanner interface{ Scan(dest ...any) error }) (*domain.EligibleCustomer, error) {
	var (
		customerID    string
		mbAccountID   string
		email         string
		pomeloID      sql.NullString
		cardPartnerID sql.NullString
		cardLastFour  sql.NullString
	)

	if err := scanner.Scan(
		&customerID,
		&mbAccountID,
		&email,
		&pomeloID,
		&cardPartnerID,
		&cardLastFour,
	); err != nil {
		return nil, err
	}

	if !pomeloID.Valid || pomeloID.String == "" || !cardPartnerID.Valid || cardPartnerID.String == "" {
		return nil, nil
	}

	customer := &domain.EligibleCustomer{
		CustomerID:    customerID,
		MBAccountID:   mbAccountID,
		Email:         email,
		PomeloID:      pomeloID.String,
		CardPartnerID: cardPartnerID.String,
	}
	if cardLastFour.Valid {
		customer.CardLastFour = cardLastFour.String
	}

	return customer, nil
}
