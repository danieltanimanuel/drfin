package assets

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

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterHandler(r *mux.Router) {
	h.registerGoals(r)
	h.registerNetWorth(r)
	r.HandleFunc("/assets", h.List).Methods("GET")
	r.HandleFunc("/assets", h.Create).Methods("POST")
	r.HandleFunc("/assets/{id}/entries", h.Entries).Methods("GET")
	r.HandleFunc("/assets/{id}/value", h.SetValue).Methods("PUT")
	r.HandleFunc("/assets/{id}/quantity", h.SetQuantity).Methods("PUT")
	r.HandleFunc("/assets/{id}/maturity", h.SetMaturity).Methods("PUT")
	r.HandleFunc("/assets/{id}/coupon", h.SetCouponTerms).Methods("PUT")
	r.HandleFunc("/assets/{id}/coupons", h.Coupons).Methods("GET")
	r.HandleFunc("/asset-coupons/{id}", h.DeleteCoupon).Methods("DELETE")
	r.HandleFunc("/assets/bond-schedule", h.BondSchedule).Methods("GET")
	r.HandleFunc("/assets/bond-calendar/sync", h.SyncBondCalendar).Methods("POST")
}

func (h *Handler) SetMaturity(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid asset id", http.StatusBadRequest)
		return
	}

	var req MaturityRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if err := h.service.SetMaturity(ctx, id, req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("Error encoding assets response: %v", err)
	}
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, accounts.ErrInvalidInput):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, ErrCouponNotFound):
		http.Error(w, "coupon not found", http.StatusNotFound)
	case errors.Is(err, ErrGoalNotFound):
		http.Error(w, "goal not found", http.StatusNotFound)
	case errors.Is(err, ErrAssetNotFound):
		http.Error(w, "asset not found", http.StatusNotFound)
	case errors.Is(err, ErrAssetExists), errors.Is(err, ErrGoalExists):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		log.Printf("Assets error: %v", err)
		http.Error(w, "Failed to process asset request", http.StatusInternalServerError)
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

	list, err := h.service.List(ctx, ownerID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, list)
}

func (h *Handler) Entries(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid asset id", http.StatusBadRequest)
		return
	}

	list, err := h.service.ListEntries(ctx, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, list)
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var req CreateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	id, err := h.service.Create(ctx, req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func (h *Handler) SetValue(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid asset id", http.StatusBadRequest)
		return
	}

	var req ValueRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if err := h.service.SetValue(ctx, id, req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func (h *Handler) SetQuantity(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req QuantityRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := h.service.SetQuantity(ctx, id, req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func (h *Handler) SetCouponTerms(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid asset id", http.StatusBadRequest)
		return
	}

	var req CouponTermsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if err := h.service.SetCouponTerms(ctx, id, req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func (h *Handler) Coupons(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid asset id", http.StatusBadRequest)
		return
	}

	list, err := h.service.ListCoupons(ctx, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, list)
}

// DeleteCoupon unlinks a coupon; {id} is the transaction id.
func (h *Handler) DeleteCoupon(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid transaction id", http.StatusBadRequest)
		return
	}

	if err := h.service.DeleteCoupon(ctx, id); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"transaction_id": id})
}
