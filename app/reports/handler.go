package reports

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterHandler(r *mux.Router) {
	r.HandleFunc("/reports/sheets/export", h.ExportToSheets).Methods("POST")
}

func (h *Handler) ExportToSheets(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()

	res, err := h.service.ExportToSheets(ctx)
	if errors.Is(err, ErrSheets) {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if err != nil {
		log.Printf("Sheets report error: %v", err)
		http.Error(w, "Failed to export the expense report", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(res); err != nil {
		log.Printf("Error encoding sheets report response: %v", err)
	}
}
