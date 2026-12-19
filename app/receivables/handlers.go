package receivables

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"drfin/app/accounts"

	"github.com/gorilla/mux"
)

// loanAccountGroupID is the group of the legacy receivable accounts; they are not payment targets.
const loanAccountGroupID = 7

type Handler struct {
	repo     *Repository
	accounts *accounts.Service
}

func NewHandler(repo *Repository, accountsService *accounts.Service) *Handler {
	return &Handler{repo: repo, accounts: accountsService}
}

func (h *Handler) RegisterHandler(r *mux.Router) {
	r.HandleFunc("/receivables", h.List).Methods("GET")
	r.HandleFunc("/receivables/{id}/entries", h.Entries).Methods("GET")
	r.HandleFunc("/receivables/{id}/accounts", h.Accounts).Methods("GET")
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("Error encoding receivables response: %v", err)
	}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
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

	list, err := h.repo.List(ctx, ownerID)
	if err != nil {
		http.Error(w, "Failed to retrieve receivables", http.StatusInternalServerError)
		return
	}
	writeJSON(w, list)
}

func (h *Handler) Entries(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid receivable id", http.StatusBadRequest)
		return
	}

	list, err := h.repo.ListEntries(ctx, id)
	if err != nil {
		http.Error(w, "Failed to retrieve entries", http.StatusInternalServerError)
		return
	}
	writeJSON(w, list)
}

// Accounts lists the accounts that can receive a repayment: the receivable owner's open accounts.
func (h *Handler) Accounts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid receivable id", http.StatusBadRequest)
		return
	}

	ownerID, err := h.repo.GetOwnerID(ctx, id)
	if err != nil {
		if errors.Is(err, ErrReceivableNotFound) {
			http.Error(w, "receivable not found", http.StatusNotFound)
			return
		}
		http.Error(w, "Failed to retrieve receivable", http.StatusInternalServerError)
		return
	}

	all, err := h.accounts.GetOpenAccounts(&ownerID)
	if err != nil {
		http.Error(w, "Failed to retrieve accounts", http.StatusInternalServerError)
		return
	}

	type option struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	options := []option{}
	for _, a := range all {
		if a.AccountGroup.ID == loanAccountGroupID || a.Currency != accounts.CurrencyIDR {
			continue
		}
		options = append(options, option{ID: a.ID, Name: a.Name})
	}
	writeJSON(w, options)
}
