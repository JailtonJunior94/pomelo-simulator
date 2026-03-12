package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/application"
	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
)

func NewRootCommand(service application.Service, out io.Writer) *cobra.Command {
	command := &cobra.Command{
		Use:          "pomelo-sim",
		SilenceUsage: true,
	}

	command.AddCommand(
		newAuthorizeCommand(service, out),
		newAdjustmentCommand(service, out),
		newNotificationCommand(service, out),
		newListTransactionsCommand(service, out),
		newGetTransactionCommand(service, out),
		newPopulatePomeloFilesCommand(service, out),
		newRefundCommand(service, out),
		newReversalCommand(service, out),
	)

	return command
}

func newAuthorizeCommand(service application.Service, out io.Writer) *cobra.Command {
	var (
		authorizationType string
		amount            int64
		currency          string
		merchantName      string
	)

	command := &cobra.Command{
		Use:   "authorize",
		Short: "Create an authorization transaction",
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := service.CreateAuthorization(cmd.Context(), application.CreateAuthorizationInput{
				AuthorizationType: authorizationType,
				Amount:            amount,
				Currency:          currency,
				MerchantName:      merchantName,
			})
			if err != nil {
				return err
			}

			return printJSON(out, result)
		},
	}

	command.Flags().StringVar(&authorizationType, "type", "purchase", "Authorization type")
	command.Flags().Int64Var(&amount, "amount", 0, "Amount in cents")
	command.Flags().StringVar(&currency, "currency", "USD", "Currency code")
	command.Flags().StringVar(&merchantName, "merchant-name", "", "Merchant name override")
	_ = command.MarkFlagRequired("amount")

	return command
}

func newAdjustmentCommand(service application.Service, out io.Writer) *cobra.Command {
	var (
		adjustmentType string
		amount         int64
		currency       string
	)

	command := &cobra.Command{
		Use:   "adjustment",
		Short: "Create an adjustment transaction",
		RunE: func(cmd *cobra.Command, _ []string) error {
			transaction, err := service.CreateAdjustment(cmd.Context(), application.CreateAdjustmentInput{
				AdjustmentType: adjustmentType,
				Amount:         amount,
				Currency:       currency,
				Transaction:    map[string]any{"source": "cli"},
				Merchant:       map[string]any{"source": "cli"},
				Card:           map[string]any{"source": "cli"},
				User:           map[string]any{"source": "cli"},
			})
			if err != nil {
				return err
			}

			return printJSON(out, transaction)
		},
	}

	command.Flags().StringVar(&adjustmentType, "type", "capture", "Adjustment type")
	command.Flags().Int64Var(&amount, "amount", 0, "Amount in cents")
	command.Flags().StringVar(&currency, "currency", "USD", "Currency code")
	_ = command.MarkFlagRequired("amount")

	return command
}

func newNotificationCommand(service application.Service, out io.Writer) *cobra.Command {
	var eventID string

	command := &cobra.Command{
		Use:   "notification",
		Short: "Send an active notification",
		RunE: func(cmd *cobra.Command, _ []string) error {
			transaction, err := service.CreateNotification(cmd.Context(), application.CreateNotificationInput{
				EventID:     eventID,
				EventDetail: map[string]any{"source": "cli"},
			})
			if err != nil {
				return err
			}

			return printJSON(out, transaction)
		},
	}

	command.Flags().StringVar(&eventID, "event-id", "", "Event identifier")
	_ = command.MarkFlagRequired("event-id")

	return command
}

func newListTransactionsCommand(service application.Service, out io.Writer) *cobra.Command {
	var (
		rawStatus string
		rawType   string
	)

	command := &cobra.Command{
		Use:   "list-transactions",
		Short: "List transactions",
		RunE: func(cmd *cobra.Command, _ []string) error {
			var input application.ListTransactionsInput
			if rawStatus != "" {
				status := domain.Status(rawStatus)
				input.Status = &status
			}
			if rawType != "" {
				transactionType := domain.TransactionType(rawType)
				input.TransactionType = &transactionType
			}

			transactions, err := service.ListTransactions(cmd.Context(), input)
			if err != nil {
				return err
			}

			return printJSON(out, map[string]any{"items": transactions})
		},
	}

	command.Flags().StringVar(&rawStatus, "status", "", "Filter by status")
	command.Flags().StringVar(&rawType, "type", "", "Filter by transaction type")

	return command
}

func newGetTransactionCommand(service application.Service, out io.Writer) *cobra.Command {
	command := &cobra.Command{
		Use:   "get-transaction <id>",
		Short: "Get a transaction by id",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			detail, err := service.GetTransaction(cmd.Context(), args[0])
			if err != nil {
				return err
			}

			return printJSON(out, detail)
		},
	}

	return command
}

func newRefundCommand(service application.Service, out io.Writer) *cobra.Command {
	var amount int64

	command := &cobra.Command{
		Use:   "refund <id>",
		Short: "Create a refund for a transaction",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var refundAmount *int64
			if amount > 0 {
				refundAmount = &amount
			}

			transaction, err := service.CreateRefund(cmd.Context(), application.CreateRefundInput{
				ParentTransactionID: args[0],
				Amount:              refundAmount,
			})
			if err != nil {
				return err
			}

			return printJSON(out, map[string]any{
				"transaction_id": transaction.ID,
				"status":         transaction.Status,
				"message":        "refund persisted and dispatched",
			})
		},
	}

	command.Flags().Int64Var(&amount, "amount", 0, "Refund amount in cents")

	return command
}

func newReversalCommand(service application.Service, out io.Writer) *cobra.Command {
	command := &cobra.Command{
		Use:   "reversal <id>",
		Short: "Create a reversal for a transaction",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			transaction, err := service.CreateReversal(cmd.Context(), application.CreateReversalInput{
				ParentTransactionID: args[0],
			})
			if err != nil {
				return err
			}

			return printJSON(out, map[string]any{
				"transaction_id": transaction.ID,
				"status":         transaction.Status,
				"message":        "reversal persisted and dispatched",
			})
		},
	}

	return command
}

func newPopulatePomeloFilesCommand(service application.Service, out io.Writer) *cobra.Command {
	command := &cobra.Command{
		Use:   "populate-pomelo-files",
		Short: "Populate Pomelo transaction and presentment files from card operations",
		RunE: func(cmd *cobra.Command, _ []string) error {
			result, err := service.PopulatePomeloFiles(cmd.Context())
			if err != nil {
				return err
			}

			_, err = fmt.Fprintf(
				out,
				"Total: %d operacoes processadas. %d transacoes criadas. %d apresentacoes criadas.\n",
				result.TotalProcessed,
				result.TransactionsCreated,
				result.PresentmentsCreated,
			)
			if err != nil {
				return fmt.Errorf("write cli output: %w", err)
			}

			return nil
		},
	}

	return command
}

func printJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return fmt.Errorf("encode cli output: %w", err)
	}

	return nil
}
