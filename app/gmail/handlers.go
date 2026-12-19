package gmail

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"database/sql"
	"encoding/json"
	"errors"
	"github.com/gorilla/mux"
	"log"
	"strconv"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{
		service: service,
	}
}

func (h *Handler) RegisterHandler(r *mux.Router) {
	r.HandleFunc("/scan-email", h.scanEmail).Methods("POST")
	r.HandleFunc("/scan-email/status", h.syncStatus).Methods("GET")
	r.HandleFunc("/scan-email/last", h.lastSync).Methods("GET")
	r.HandleFunc("/scan-email/runs", h.syncRuns).Methods("GET")
	r.HandleFunc("/scan-email/runs/{id:[0-9]+}", h.syncRun).Methods("GET")
}

func (h *Handler) scanEmail(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()

	ownerIDs, err := ownerIDsFromQuery(r)
	if err != nil {
		http.Error(w, "invalid owner id", http.StatusBadRequest)
		return
	}

	results, err := h.service.SyncOwners(ctx, ownerIDs)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, sql.ErrNoRows) {
			status = http.StatusNotFound
		}
		http.Error(w, fmt.Sprintf("email sync failed: %v", err), status)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	for _, res := range results {
		if !res.OK {
			w.WriteHeader(http.StatusInternalServerError) // any owner failing keeps a failing status
			break
		}
	}
	if err := json.NewEncoder(w).Encode(results); err != nil {
		log.Printf("Error encoding sync results: %v", err)
	}
}

// ownerIDsFromQuery reads repeated ?owner=<id> parameters (duplicates dropped). Empty means all owners.
func ownerIDsFromQuery(r *http.Request) ([]int, error) {
	var ids []int
	seen := map[int]bool{}
	for _, v := range r.URL.Query()["owner"] {
		id, err := strconv.Atoi(v)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("invalid owner id %q", v)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (h *Handler) syncStatus(w http.ResponseWriter, r *http.Request) {
	ids, err := ownerIDsFromQuery(r)
	if err != nil {
		http.Error(w, "invalid owner id", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(h.service.progress.snapshot(ids)); err != nil {
		log.Printf("Error encoding sync status: %v", err)
	}
}

func (h *Handler) lastSync(w http.ResponseWriter, r *http.Request) {
	ids, err := ownerIDsFromQuery(r)
	if err != nil {
		http.Error(w, "invalid owner id", http.StatusBadRequest)
		return
	}
	info, err := h.service.LastSuccessful(ids)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, sql.ErrNoRows) {
			status = http.StatusNotFound
		}
		http.Error(w, fmt.Sprintf("last sync lookup failed: %v", err), status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(info); err != nil {
		log.Printf("Error encoding last sync: %v", err)
	}
}
