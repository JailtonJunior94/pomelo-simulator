package application

import (
	"context"
	"fmt"
	"time"

	"github.com/jailtonjunior/pomelo-simulator/internal/transaction/domain"
	"github.com/jailtonjunior/pomelo-simulator/pkg/observability"
)

func (s *service) PopulatePomeloFiles(ctx context.Context) (*PopulatePomeloFilesResult, error) {
	if s.filePopulationRepo == nil {
		return nil, domain.ErrFilePopulationUnavailable
	}

	ctx, span := s.o11y.Start(
		ctx,
		"transaction_application.populate_pomelo_files",
		observability.String("layer", "application"),
		observability.String("entity", "transaction"),
	)
	defer span.End()

	transactionFileName, presentmentFileName := buildPomeloFileNames(s.now())
	result := &PopulatePomeloFilesResult{}
	var afterID int64

	for {
		records, err := s.filePopulationRepo.ListCardOperationBatch(ctx, afterID, s.filePopulationBatchSize)
		if err != nil {
			span.RecordError(err)
			return nil, fmt.Errorf("list card operation batch: %w", err)
		}
		if len(records) == 0 {
			return result, nil
		}

		for _, record := range records {
			result.TotalProcessed++

			if err := s.processCardOperation(ctx, record, transactionFileName, presentmentFileName, result); err != nil {
				span.RecordError(err)
				return nil, err
			}

			afterID = record.ID
		}
	}
}

func (s *service) processCardOperation(
	ctx context.Context,
	record domain.CardOperationRecord,
	transactionFileName string,
	presentmentFileName string,
	result *PopulatePomeloFilesResult,
) error {
	switch record.OperationType {
	case domain.OperationTypePurchase:
		transactionCreated, err := s.insertTransactionIfMissing(ctx, record, transactionFileName)
		if err != nil {
			return err
		}
		if transactionCreated {
			result.TransactionsCreated++
		}

		presentmentCreated, err := s.insertPresentmentIfMissing(ctx, record, presentmentFileName)
		if err != nil {
			return err
		}
		if presentmentCreated {
			result.PresentmentsCreated++
		}
	case domain.OperationTypeReversalPurchase:
		created, err := s.insertTransactionIfMissing(ctx, record, transactionFileName)
		if err != nil {
			return err
		}
		if created {
			result.TransactionsCreated++
		}
	case domain.OperationTypeRefund:
		created, err := s.insertPresentmentIfMissing(ctx, record, presentmentFileName)
		if err != nil {
			return err
		}
		if created {
			result.PresentmentsCreated++
		}
	default:
		s.o11y.Logger().Info(
			ctx,
			"PopulatePomeloFiles: unsupported operation type skipped",
			observability.String("operation_type", record.OperationType),
		)
	}

	return nil
}

func (s *service) insertTransactionIfMissing(ctx context.Context, record domain.CardOperationRecord, fileName string) (bool, error) {
	exists, err := s.filePopulationRepo.TransactionFileExists(ctx, record.IssuerTransactionID, record.OperationType)
	if err != nil {
		return false, fmt.Errorf("check transaction file existence: %w", err)
	}
	if exists {
		return false, nil
	}

	err = s.filePopulationRepo.InsertTransactionFile(ctx, domain.TransactionFileInsertParams{
		FileName:              fileName,
		CreatedAt:             record.CreatedAt,
		TransactionID:         record.IssuerTransactionID,
		TransactionType:       record.OperationType,
		CardID:                record.CardID,
		UserID:                record.MBAccountID,
		Origin:                domain.PomeloFileOriginCLISimulator,
		MerchantName:          record.Establishment,
		LocalAmount:           record.AmountTransaction,
		TransactionAmount:     record.AmountTransaction,
		LocalCurrency:         record.CurrencySource,
		TransactionCurrency:   record.CurrencySource,
		OriginalTransactionID: record.OriginalIssuerTransactionID,
	})
	if err != nil {
		return false, fmt.Errorf("insert transaction file: %w", err)
	}

	return true, nil
}

func (s *service) insertPresentmentIfMissing(ctx context.Context, record domain.CardOperationRecord, fileName string) (bool, error) {
	exists, err := s.filePopulationRepo.PresentmentFileExists(ctx, record.IssuerTransactionID, record.OperationType)
	if err != nil {
		return false, fmt.Errorf("check presentment file existence: %w", err)
	}
	if exists {
		return false, nil
	}

	err = s.filePopulationRepo.InsertPresentmentFile(ctx, domain.PresentmentFileInsertParams{
		FileName:            fileName,
		CreatedAt:           record.CreatedAt,
		PublicID:            record.CreatedGlobalID,
		TransactionID:       record.IssuerTransactionID,
		TransactionDateTime: record.DateAuthorization,
		TransactionType:     record.OperationType,
		UserID:              record.MBAccountID,
		CardID:              record.CardID,
		MerchantName:        record.Establishment,
		TransactionAmount:   record.AmountTransaction,
		SettlementAmount:    record.AmountTransaction,
		DebitAmount:         record.AmountTransaction,
		SettlementCurrency:  record.CurrencySource,
	})
	if err != nil {
		return false, fmt.Errorf("insert presentment file: %w", err)
	}

	return true, nil
}

func buildPomeloFileNames(now time.Time) (string, string) {
	currentDate := now.UTC().Format("2006-01-02")
	return "/transaction_" + currentDate + "_mercadobitcoin_bra.csv",
		"/presentment_" + currentDate + "_mercadobitcoin_bra.csv"
}
