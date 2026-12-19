package transactions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"drfin/app/accounts"
	"drfin/app/assets"

	"github.com/gorilla/mux"
)

type ToAssetRequest struct {
	KeepAmount string `json:"keep_amount"` // fee that stays an Expense; empty or 0 moves everything
	Asset      string `json:"asset"`       // an existing name is reused, a new one is created
	AssetType  string `json:"asset_type"`  // used only when the asset is new
	Quantity   string `json:"quantity"`    // optional
}

type ToAssetResult struct {
	TransactionID int    `json:"transaction_id"`
	AssetID       int    `json:"asset_id"`
	EntryID       int    `json:"entry_id"`
	AssetAmount   string `json:"asset_amount"`
}

// MoveToAsset records an Expense as buying an asset. With nothing kept, the Expense
// becomes a negative Adjustment; otherwise it keeps req.KeepAmount and stays an Expense.
// Either way the money already left the account, so no account balance is touched.
func (s *Service) MoveToAsset(ctx context.Context, id int, req ToAssetRequest) (ToAssetResult, error) {
	if id <= 0 {
		return ToAssetResult{}, fmt.Errorf("%w: invalid transaction id", ErrInvalidEdit)
	}
	keep := "0.00"
	if strings.TrimSpace(req.KeepAmount) != "" {
		var err error
		if keep, err = accounts.NormalizeAmount(req.KeepAmount); err != nil {
			return ToAssetResult{}, err
		}
	}
	name, err := assets.ValidateName(req.Asset)
	if err != nil {
		return ToAssetResult{}, err
	}
	if err := assets.ValidateType(req.AssetType); err != nil {
		return ToAssetResult{}, err
	}
	quantity, err := assets.ValidateQuantity(req.Quantity)
	if err != nil {
		return ToAssetResult{}, err
	}
	adjType, err := s.TransactionTypeRepo.GetTransactionTypeByName(adjustmentTypeName)
	if err != nil {
		return ToAssetResult{}, err
	}

	tx, err := s.Repository.db.BeginTx(ctx, nil)
	if err != nil {
		return ToAssetResult{}, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	t, err := s.Repository.GetTransactionForUpdateTx(ctx, tx, id)
	if err != nil {
		return ToAssetResult{}, err
	}
	if t.Status == StatusCancelled {
		return ToAssetResult{}, ErrAlreadyCancelled
	}
	if t.TypeID != 1 { // Expense
		return ToAssetResult{}, fmt.Errorf("%w: only an Expense can be moved to an asset", ErrInvalidEdit)
	}
	if err := s.requireIDR(tx, t.AccountID); err != nil {
		return ToAssetResult{}, err
	}
	linked, err := s.AssetRepo.HasEntryForTransactionTx(ctx, tx, id)
	if err != nil {
		return ToAssetResult{}, err
	}
	if linked {
		return ToAssetResult{}, fmt.Errorf("%w: undo it first to move it again", ErrHasAsset)
	}

	total := t.Amount.Text('f', 2)
	totalRat, ok1 := new(big.Rat).SetString(total)
	keepRat, ok2 := new(big.Rat).SetString(keep)
	if !ok1 || !ok2 {
		return ToAssetResult{}, fmt.Errorf("could not parse amounts %q, %q", total, keep)
	}
	if keepRat.Sign() < 0 || keepRat.Cmp(totalRat) >= 0 {
		return ToAssetResult{}, fmt.Errorf("%w: fee must be 0 or more and below %s", ErrInvalidEdit, total)
	}
	moved := new(big.Rat).Sub(totalRat, keepRat)

	ownerID, err := s.AccountRepo.GetOwnerID(t.AccountID)
	if err != nil {
		return ToAssetResult{}, err
	}

	if keepRat.Sign() == 0 {
		err = s.Repository.SetTypeAndAmountTx(ctx, tx, id, adjType.ID, new(big.Rat).Neg(moved).FloatString(2))
	} else {
		err = s.Repository.SetAmountTx(ctx, tx, id, keep)
	}
	if err != nil {
		return ToAssetResult{}, err
	}

	assetID, err := s.AssetRepo.FindOrCreateTx(ctx, tx, ownerID, name, req.AssetType)
	if err != nil {
		return ToAssetResult{}, err
	}
	entryID, err := s.AssetRepo.AddEntryTx(ctx, tx, assetID, &id, assets.KindBuy, moved.FloatString(2), quantity)
	if err != nil {
		return ToAssetResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return ToAssetResult{}, fmt.Errorf("failed to commit move to asset: %w", err)
	}

	return ToAssetResult{TransactionID: id, AssetID: assetID, EntryID: entryID, AssetAmount: moved.FloatString(2)}, nil
}

type SellAssetRequest struct {
	AssetID  int    `json:"asset_id"`
	Cost     string `json:"cost"`     // part of the asset's cost being sold
	Quantity string `json:"quantity"` // optional; a full sale always takes all units
}

type SellAssetResult struct {
	TransactionID int    `json:"transaction_id"`
	EntryID       int    `json:"entry_id"`
	Gain          string `json:"gain"` // negative = loss
}

// SellAsset records an Income as money received for selling (or maturing) an asset.
// A profit stays as the Income; otherwise the Income becomes a positive Adjustment.
// The money already reached the account, so no account balance is touched.
func (s *Service) SellAsset(ctx context.Context, id int, req SellAssetRequest) (SellAssetResult, error) {
	if id <= 0 || req.AssetID <= 0 {
		return SellAssetResult{}, fmt.Errorf("%w: transaction and asset are required", ErrInvalidEdit)
	}
	cost, err := accounts.NormalizeAmount(req.Cost)
	if err != nil {
		return SellAssetResult{}, err
	}
	quantity, err := assets.ValidateQuantity(req.Quantity)
	if err != nil {
		return SellAssetResult{}, err
	}
	adjType, err := s.TransactionTypeRepo.GetTransactionTypeByName(adjustmentTypeName)
	if err != nil {
		return SellAssetResult{}, err
	}

	tx, err := s.Repository.db.BeginTx(ctx, nil)
	if err != nil {
		return SellAssetResult{}, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	// Lock order: transaction row, then asset row (same as move and undo).
	t, err := s.Repository.GetTransactionForUpdateTx(ctx, tx, id)
	if err != nil {
		return SellAssetResult{}, err
	}
	if t.Status == StatusCancelled {
		return SellAssetResult{}, ErrAlreadyCancelled
	}
	if t.TypeID != 2 { // Income
		return SellAssetResult{}, fmt.Errorf("%w: only an Income can be a sale", ErrInvalidEdit)
	}
	linked, err := s.AssetRepo.HasEntryForTransactionTx(ctx, tx, id)
	if err != nil {
		return SellAssetResult{}, err
	}
	if linked {
		return SellAssetResult{}, fmt.Errorf("%w: undo it first", ErrHasAsset)
	}

	holding, err := s.AssetRepo.LockHoldingTx(ctx, tx, req.AssetID)
	if err != nil {
		return SellAssetResult{}, err
	}
	ownerID, err := s.AccountRepo.GetOwnerID(t.AccountID)
	if err != nil {
		return SellAssetResult{}, err
	}
	if holding.OwnerID != ownerID {
		return SellAssetResult{}, fmt.Errorf("%w: the asset belongs to another owner", ErrInvalidEdit)
	}

	proceeds := t.Amount.Text('f', 2)
	proceedsRat, ok1 := new(big.Rat).SetString(proceeds)
	costRat, ok2 := new(big.Rat).SetString(cost)
	heldRat, ok3 := new(big.Rat).SetString(holding.Cost)
	if !ok1 || !ok2 || !ok3 {
		return SellAssetResult{}, fmt.Errorf("could not parse sale amounts of transaction %d", id)
	}
	if costRat.Sign() <= 0 || costRat.Cmp(heldRat) > 0 {
		return SellAssetResult{}, fmt.Errorf("%w: cost sold must be above 0 and at most %s", ErrInvalidEdit, holding.Cost)
	}

	held := new(big.Rat) // zero when no units are tracked
	if holding.Quantity != "" {
		if _, ok := held.SetString(holding.Quantity); !ok {
			return SellAssetResult{}, fmt.Errorf("could not parse asset quantity %q", holding.Quantity)
		}
	}
	if costRat.Cmp(heldRat) == 0 && held.Sign() > 0 {
		quantity = &holding.Quantity // nothing is left, so every unit is sold
	} else if quantity != nil {
		q, ok := new(big.Rat).SetString(*quantity)
		if !ok || q.Cmp(held) > 0 {
			return SellAssetResult{}, fmt.Errorf("%w: units sold exceed the %s held", ErrInvalidEdit, held.FloatString(6))
		}
	}

	gain := new(big.Rat).Sub(proceedsRat, costRat)
	if gain.Sign() > 0 {
		err = s.Repository.SetAmountTx(ctx, tx, id, gain.FloatString(2))
	} else {
		err = s.Repository.SetTypeAndAmountTx(ctx, tx, id, adjType.ID, proceeds)
	}
	if err != nil {
		return SellAssetResult{}, err
	}

	entryID, err := s.AssetRepo.AddSellTx(ctx, tx, req.AssetID, id, cost, proceeds, quantity)
	if err != nil {
		return SellAssetResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return SellAssetResult{}, fmt.Errorf("failed to commit sale: %w", err)
	}
	return SellAssetResult{TransactionID: id, EntryID: entryID, Gain: gain.FloatString(2)}, nil
}

// UndoAssetEntry removes an asset entry. A Buy gives the Expense its amount (and type)
// back, a Sell does the same for the Income; an Opening entry has no transaction.
// No account balance is touched.
func (s *Service) UndoAssetEntry(ctx context.Context, entryID int) error {
	if entryID <= 0 {
		return fmt.Errorf("%w: invalid entry id", ErrInvalidEdit)
	}
	adjType, err := s.TransactionTypeRepo.GetTransactionTypeByName(adjustmentTypeName)
	if err != nil {
		return err
	}

	tx, err := s.Repository.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	entry, err := s.AssetRepo.GetEntryTx(ctx, tx, entryID)
	if err != nil {
		return err
	}

	switch entry.Kind {
	case assets.KindOpening: // nothing to restore
	case assets.KindBuy:
		t, err := s.Repository.GetTransactionForUpdateTx(ctx, tx, entry.TransactionID)
		if err != nil {
			return err
		}
		if t.Status == StatusCancelled {
			return ErrAlreadyCancelled
		}
		current, ok1 := new(big.Rat).SetString(t.Amount.Text('f', 2))
		moved, ok2 := new(big.Rat).SetString(entry.Amount)
		if !ok1 || !ok2 {
			return fmt.Errorf("could not parse amounts of asset entry %d", entryID)
		}
		switch t.TypeID {
		case 1: // fee was kept as the Expense
			err = s.Repository.SetAmountTx(ctx, tx, t.ID, new(big.Rat).Add(current, moved).FloatString(2))
		case adjType.ID: // whole amount was moved
			err = s.Repository.SetTypeAndAmountTx(ctx, tx, t.ID, 1, new(big.Rat).Neg(current).FloatString(2))
		default:
			return fmt.Errorf("%w: transaction %d has an unexpected type", ErrInvalidEdit, t.ID)
		}
		if err != nil {
			return err
		}
	case assets.KindSell:
		t, err := s.Repository.GetTransactionForUpdateTx(ctx, tx, entry.TransactionID)
		if err != nil {
			return err
		}
		if t.Status == StatusCancelled {
			return ErrAlreadyCancelled
		}
		if t.TypeID != 2 && t.TypeID != adjType.ID {
			return fmt.Errorf("%w: transaction %d has an unexpected type", ErrInvalidEdit, t.ID)
		}
		// The Income was exactly the money received.
		if err := s.Repository.SetTypeAndAmountTx(ctx, tx, t.ID, 2, entry.Proceeds); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%w: this entry cannot be undone", ErrInvalidEdit)
	}

	if err := s.AssetRepo.DeleteEntryTx(ctx, tx, entry.ID, entry.AssetID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit undo: %w", err)
	}
	return nil
}

type CouponRequest struct {
	AssetID int `json:"asset_id"`
}

// LinkCoupon records an Income as a coupon of a bond. The transaction and
// the account balance are not changed.
func (s *Service) LinkCoupon(ctx context.Context, id int, req CouponRequest) error {
	if id <= 0 || req.AssetID <= 0 {
		return fmt.Errorf("%w: transaction and bond are required", ErrInvalidEdit)
	}
	tx, err := s.Repository.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	// Lock order: transaction row, then asset row (same as move, sell and undo).
	t, err := s.Repository.GetTransactionForUpdateTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if t.Status == StatusCancelled {
		return ErrAlreadyCancelled
	}
	if t.TypeID != 2 { // Income
		return fmt.Errorf("%w: only an Income can be a coupon", ErrInvalidEdit)
	}
	linked, err := s.AssetRepo.HasEntryForTransactionTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if linked {
		return fmt.Errorf("%w: undo it first", ErrHasAsset)
	}
	holding, err := s.AssetRepo.LockHoldingTx(ctx, tx, req.AssetID)
	if err != nil {
		return err
	}
	ownerID, err := s.AccountRepo.GetOwnerID(t.AccountID)
	if err != nil {
		return err
	}
	if holding.OwnerID != ownerID || holding.Type != assets.TypeBond {
		return fmt.Errorf("%w: choose a bond of the same owner", ErrInvalidEdit)
	}
	if err := s.AssetRepo.AddCouponTx(ctx, tx, req.AssetID, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit coupon: %w", err)
	}
	return nil
}

func writeAssetError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, accounts.ErrInvalidInput), errors.Is(err, ErrInvalidEdit):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, ErrTransactionNotFound):
		http.Error(w, "transaction not found", http.StatusNotFound)
	case errors.Is(err, assets.ErrEntryNotFound):
		http.Error(w, "entry not found", http.StatusNotFound)
	case errors.Is(err, assets.ErrAssetNotFound):
		http.Error(w, "asset not found", http.StatusNotFound)
	case errors.Is(err, ErrAlreadyCancelled), errors.Is(err, ErrHasAsset), errors.Is(err, assets.ErrAlreadySold):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		log.Printf("Asset transaction error: %v", err)
		http.Error(w, "Failed to update asset", http.StatusInternalServerError)
	}
}

func (h *Handler) MoveToAsset(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid transaction id", http.StatusBadRequest)
		return
	}

	var req ToAssetRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	result, err := h.service.MoveToAsset(ctx, id, req)
	if err != nil {
		writeAssetError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("Error encoding move to asset result: %v", err)
	}
}

func (h *Handler) SellAsset(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid transaction id", http.StatusBadRequest)
		return
	}

	var req SellAssetRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	result, err := h.service.SellAsset(ctx, id, req)
	if err != nil {
		writeAssetError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("Error encoding sale result: %v", err)
	}
}

func (h *Handler) UndoAssetEntry(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid entry id", http.StatusBadRequest)
		return
	}

	if err := h.service.UndoAssetEntry(ctx, id); err != nil {
		writeAssetError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]int{"entry_id": id}); err != nil {
		log.Printf("Error encoding asset undo result: %v", err)
	}
}

func (h *Handler) LinkCoupon(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid transaction id", http.StatusBadRequest)
		return
	}

	var req CouponRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if err := h.service.LinkCoupon(ctx, id, req); err != nil {
		writeAssetError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]int{"transaction_id": id}); err != nil {
		log.Printf("Error encoding coupon result: %v", err)
	}
}
