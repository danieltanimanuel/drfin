package bucketlist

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
	r.HandleFunc("/bucket-list", h.List).Methods("GET")
	r.HandleFunc("/bucket-list", h.Create).Methods("POST")
	r.HandleFunc("/bucket-list/{id}", h.Update).Methods("PUT")
	r.HandleFunc("/bucket-list/{id}/stage", h.SetStage).Methods("PUT")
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
	page, err := h.service.List(ctx, ownerID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, page)
}

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var req ItemRequest
	if !decodeBody(w, r, &req) {
		return
	}
	id, err := h.service.Create(ctx, req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req ItemRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := h.service.Update(ctx, id, req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func (h *Handler) SetStage(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req StageRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := h.service.SetStage(ctx, id, req.Stage); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func pathID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "Invalid id", http.StatusBadRequest)
		return 0, false
	}
	return id, true
}

func decodeBody(w http.ResponseWriter, r *http.Request, v interface{}) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("Error encoding bucket list response: %v", err)
	}
}

func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, accounts.ErrInvalidInput):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, ErrItemNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, ErrGoalTaken):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		log.Printf("Bucket list error: %v", err)
		http.Error(w, "Failed to process bucket list request", http.StatusInternalServerError)
	}
}
