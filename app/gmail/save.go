package gmail

import (
	"context"
	"drfin/app/transactions"
	"fmt"
)

func (s *Service) saveTransaction(ctx context.Context, data *GmailExtractedData, dto *transactions.CreateTransactionDTO) error {
	dto.OwnerID = data.OwnerID
	created, err := s.transactionService.CreateTransaction(ctx, *dto)
	if err != nil {
		return fmt.Errorf("error creating transaction: %w", err)
	}
	id := int64(created.ID)
	data.TransactionID = &id
	return nil
}
