package cli_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/application"
	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	transactioncli "github.com/jailtonjunior/pomelo-simulator/internal/transaction/infrastructure/cli"
	"github.com/stretchr/testify/require"
)

func TestAuthorizeCommand(t *testing.T) {
	t.Parallel()

	service := &fakeService{
		authorizationResult: &application.AuthorizationResult{
			Items: []domain.Transaction{{ID: "tx-1", Status: domain.StatusApproved}},
		},
	}
	output := &bytes.Buffer{}
	command := transactioncli.NewRootCommand(service, output)
	command.SetArgs([]string{"authorize", "--type", "purchase", "--amount", "1000", "--currency", "USD"})

	require.NoError(t, command.Execute())
	require.Equal(t, "purchase", service.authorizationInput.AuthorizationType)
	require.Contains(t, output.String(), `"items"`)
}

func TestRefundCommand(t *testing.T) {
	t.Parallel()

	service := &fakeService{
		transaction: &domain.Transaction{ID: "refund-1", Status: domain.StatusRefunded},
	}
	output := &bytes.Buffer{}
	command := transactioncli.NewRootCommand(service, output)
	command.SetArgs([]string{"refund", "tx-parent", "--amount", "300"})

	require.NoError(t, command.Execute())
	require.Equal(t, "tx-parent", service.refundInput.ParentTransactionID)
	require.NotNil(t, service.refundInput.Amount)
	require.EqualValues(t, 300, *service.refundInput.Amount)
}

func TestReversalCommand(t *testing.T) {
	t.Parallel()

	service := &fakeService{
		transaction: &domain.Transaction{ID: "reversal-1", Status: domain.StatusReversed},
	}
	output := &bytes.Buffer{}
	command := transactioncli.NewRootCommand(service, output)
	command.SetArgs([]string{"reversal", "tx-parent"})

	require.NoError(t, command.Execute())
	require.Contains(t, output.String(), `"transaction_id": "reversal-1"`)
}

func TestPopulatePomeloFilesCommand(t *testing.T) {
	t.Parallel()

	service := &fakeService{
		populateResult: &application.PopulatePomeloFilesResult{
			TotalProcessed:      3,
			TransactionsCreated: 2,
			PresentmentsCreated: 2,
		},
	}
	output := &bytes.Buffer{}
	command := transactioncli.NewRootCommand(service, output)
	command.SetArgs([]string{"populate-pomelo-files"})

	require.NoError(t, command.Execute())
	require.Contains(t, output.String(), "Total: 3 operacoes processadas. 2 transacoes criadas. 2 apresentacoes criadas.")
}

func TestPopulatePomeloFilesCommandPropagatesError(t *testing.T) {
	t.Parallel()

	service := &fakeService{populateErr: errors.New("db unavailable")}
	output := &bytes.Buffer{}
	command := transactioncli.NewRootCommand(service, output)
	command.SetArgs([]string{"populate-pomelo-files"})

	err := command.Execute()
	require.ErrorContains(t, err, "db unavailable")
}

type fakeService struct {
	transaction         *domain.Transaction
	authorizationResult *application.AuthorizationResult
	authorizationInput  application.CreateAuthorizationInput
	refundInput         application.CreateRefundInput
	populateResult      *application.PopulatePomeloFilesResult
	populateErr         error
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

func (f *fakeService) CreateRefund(_ context.Context, input application.CreateRefundInput) (*domain.Transaction, error) {
	f.refundInput = input
	return f.transaction, nil
}

func (f *fakeService) CreateReversal(context.Context, application.CreateReversalInput) (*domain.Transaction, error) {
	return f.transaction, nil
}

func (f *fakeService) GetTransaction(context.Context, string) (*application.TransactionDetail, error) {
	return &application.TransactionDetail{Transaction: f.transaction}, nil
}

func (f *fakeService) ListTransactions(context.Context, application.ListTransactionsInput) ([]domain.Transaction, error) {
	return []domain.Transaction{*f.transaction}, nil
}

func (f *fakeService) PopulatePomeloFiles(context.Context) (*application.PopulatePomeloFilesResult, error) {
	return f.populateResult, f.populateErr
}
