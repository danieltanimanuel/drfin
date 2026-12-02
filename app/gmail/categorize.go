package gmail

import (
	"context"
	"drfin/app/categoryrules"
	"drfin/app/shared/logdr"
	"drfin/app/transactions"
)

// applyCategory only touches new Gmail Expenses still at "Unknown".
// Any failure leaves "Unknown" and never fails the import.
func (s *Service) applyCategory(ctx context.Context, dto *transactions.CreateTransactionDTO, keys categoryrules.Keys) {
	if s.categoryRuleRepository == nil || dto.Type != "Expense" || dto.Category != "Unknown" {
		return
	}
	rules, err := s.categoryRuleRepository.LoadActive(ctx)
	if err != nil {
		logdr.Warn("category rules unavailable, keeping Unknown", "error", err.Error())
		return
	}
	if name, ok := categoryrules.Match(rules, keys); ok {
		dto.Category = name
	}
}