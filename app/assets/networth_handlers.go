package assets

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

func (h *Handler) registerNetWorth(r *mux.Router) {
	r.HandleFunc("/assets/networth", h.NetWorth).Methods("GET")
	r.HandleFunc("/fx-rates/sync", h.SyncRates).Methods("POST")
	r.HandleFunc("/stock-prices/sync", h.SyncPrices).Methods("POST")
}

func (h *Handler) NetWorth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ownerID, ok := ownerQuery(w, r)
	if !ok {
		return
	}
	view, err := h.service.NetWorth(ctx, ownerID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, view)
}

func (h *Handler) SyncRates(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()

	res, err := h.service.SyncRates(ctx)
	if errors.Is(err, ErrRatesUnavailable) {
		log.Printf("Exchange rates: %v", err)
		http.Error(w, err.Error()+"; the previous rates are kept", http.StatusBadGateway)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, res)
}

func (h *Handler) SyncPrices(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()

	res, err := h.service.SyncPrices(ctx)
	if errors.Is(err, ErrPricesUnavailable) {
		http.Error(w, err.Error()+"; the previous values are kept", http.StatusBadGateway)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, res)
}
