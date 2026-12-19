package transactions

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"
	"errors"
	"drfin/app/accounts"
	"drfin/app/receivables"
	"github.com/gorilla/mux"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterHandler(r *mux.Router) {
	r.HandleFunc("/transactions", h.GetAllTransactions).Methods("GET")
	r.HandleFunc("/transactions", h.CreateTransaction).Methods("POST")

	// Enhancement: Use RESTful path param instead of query param (?id=)
	// This works better with HTMX hx-put / hx-delete
	r.HandleFunc("/transactions/{id}", h.UpdateTransaction).Methods("PUT", "PATCH")
	r.HandleFunc("/accounts/{id}/adjust-balance", h.AdjustAccountBalance).Methods("POST")
	r.HandleFunc("/transactions/{id}/split", h.SplitTransaction).Methods("POST")
	r.HandleFunc("/receivable-entries/{id}/undo", h.UndoSplit).Methods("POST")
	r.HandleFunc("/receivables/{id}/repay", h.RepayReceivable).Methods("POST")
	r.HandleFunc("/transactions/{id}/to-asset", h.MoveToAsset).Methods("POST")
	r.HandleFunc("/asset-entries/{id}/undo", h.UndoAssetEntry).Methods("POST")
	r.HandleFunc("/transactions/{id}/sell-asset", h.SellAsset).Methods("POST")
	r.HandleFunc("/transactions/{id}/coupon", h.LinkCoupon).Methods("POST")
}

func (h *Handler) GetAllTransactions(w http.ResponseWriter, r *http.Request) {
	log.Printf("[Inquiry] New Request All Transactions")

	// Add request-scoped timeout to prevent long-running DB queries
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var ownerID *int
	if v := r.URL.Query().Get("owner"); v != "" {
		id, err := strconv.Atoi(v)
		if err != nil || id <= 0 {
			http.Error(w, "invalid owner id", http.StatusBadRequest)
			return
		}
		ownerID = &id
	}

	transactions, err := h.service.GetAllTransactions(ctx, ownerID)
	if err != nil {
		http.Error(
			w,
			fmt.Sprintf("Could not fetch transactions: %v", err),
			http.StatusInternalServerError,
		)
		return
	}

	GenerateNewCreatedResponse(w, transactions, http.StatusOK)
}

func (h *Handler) CreateTransaction(w http.ResponseWriter, r *http.Request) {
	// Decode body first, then apply timeout only for business logic
	var t CreateTransactionDTO
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request body: %v", err), http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	createdTransaction, err := h.service.CreateTransaction(ctx, t)
	if err != nil {
		GenerateNewErrorResponse(
			w,
			"Invalid Input data",
			"Bad Request",
			err.Error(),
			fmt.Sprintf("%v", r.Context().Value("requestID")),
			http.StatusBadRequest,
		)
		return
	}

	GenerateNewCreatedResponse(w, createdTransaction, http.StatusOK)
}

func (h *Handler) UpdateTransaction(w http.ResponseWriter, r *http.Request) {
	log.Printf("[Update] Transaction request")

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	// Enhancement: Path params are safer & cleaner than query params
	idStr := mux.Vars(r)["id"]
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		GenerateNewErrorResponse(
			w,
			"Invalid transaction ID",
			"Bad Request",
			fmt.Sprintf("invalid id: %v", idStr),
			fmt.Sprintf("%v", r.Context().Value("requestID")),
			http.StatusBadRequest,
		)
		return
	}

	var dto UpdateTransactionDTO
	if err := json.NewDecoder(r.Body).Decode(&dto); err != nil {
		GenerateNewErrorResponse(
			w,
			"Invalid request body",
			"Bad Request",
			err.Error(),
			fmt.Sprintf("%v", r.Context().Value("requestID")),
			http.StatusBadRequest,
		)
		return
	}

	updated, err := h.service.UpdateTransaction(ctx, id, dto)
	if err != nil {
		GenerateNewErrorResponse(
			w,
			"Failed to update transaction",
			"Internal Server Error",
			err.Error(),
			fmt.Sprintf("%v", r.Context().Value("requestID")),
			http.StatusInternalServerError,
		)
		return
	}

	GenerateNewCreatedResponse(w, updated, http.StatusOK)
}

func (h *Handler) AdjustAccountBalance(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid account id", http.StatusBadRequest)
		return
	}

	var req AdjustBalanceRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	result, err := h.service.AdjustAccountBalance(ctx, id, req)
	if err != nil {
		switch {
		case errors.Is(err, accounts.ErrInvalidInput):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, accounts.ErrAccountNotFound):
			http.Error(w, err.Error(), http.StatusNotFound)
		default:
			log.Printf("Error adjusting balance: %v", err)
			http.Error(w, "Failed to adjust balance", http.StatusInternalServerError)
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("Error encoding adjustment result: %v", err)
	}
}

// New handler, add after AdjustAccountBalance:
func (h *Handler) SplitTransaction(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid transaction id", http.StatusBadRequest)
		return
	}

	var req SplitRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	result, err := h.service.SplitTransaction(ctx, id, req)
	if err != nil {
		switch {
		case errors.Is(err, accounts.ErrInvalidInput), errors.Is(err, ErrInvalidEdit):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, ErrTransactionNotFound):
			http.Error(w, "transaction not found", http.StatusNotFound)
		case errors.Is(err, ErrAlreadyCancelled):
			http.Error(w, "transaction is already cancelled", http.StatusConflict)
		default:
			log.Printf("Error splitting transaction %d: %v", id, err)
			http.Error(w, "Failed to split transaction", http.StatusInternalServerError)
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("Error encoding split result: %v", err)
	}
}

func (h *Handler) UndoSplit(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid entry id", http.StatusBadRequest)
		return
	}

	result, err := h.service.UndoSplit(ctx, id)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidEdit):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, receivables.ErrEntryNotFound), errors.Is(err, ErrTransactionNotFound):
			http.Error(w, "entry not found", http.StatusNotFound)
		case errors.Is(err, ErrAlreadyCancelled):
			http.Error(w, "transaction is already cancelled", http.StatusConflict)
		default:
			log.Printf("Error undoing split entry %d: %v", id, err)
			http.Error(w, "Failed to undo split", http.StatusInternalServerError)
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("Error encoding undo result: %v", err)
	}
}

func (h *Handler) RepayReceivable(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid receivable id", http.StatusBadRequest)
		return
	}

	var req RepayRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	result, err := h.service.RepayReceivable(ctx, id, req)
	if err != nil {
		switch {
		case errors.Is(err, accounts.ErrInvalidInput), errors.Is(err, ErrInvalidEdit):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.Is(err, receivables.ErrReceivableNotFound), errors.Is(err, accounts.ErrAccountNotFound):
			http.Error(w, "receivable or account not found", http.StatusNotFound)
		default:
			log.Printf("Error recording repayment for receivable %d: %v", id, err)
			http.Error(w, "Failed to record repayment", http.StatusInternalServerError)
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil {
		log.Printf("Error encoding repayment result: %v", err)
	}
}
