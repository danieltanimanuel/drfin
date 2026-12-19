package assets

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
)

func (h *Handler) registerGoals(r *mux.Router) {
	r.HandleFunc("/assets/trend", h.Trend).Methods("GET")
	r.HandleFunc("/assets/{id}/goal", h.SetAssetGoal).Methods("PUT")
	r.HandleFunc("/goals", h.ListGoals).Methods("GET")
	r.HandleFunc("/goals", h.CreateGoal).Methods("POST")
	r.HandleFunc("/goals/{id}", h.DeleteGoal).Methods("DELETE")
	r.HandleFunc("/goals/{id}/links", h.GoalLinks).Methods("GET")
	r.HandleFunc("/goals/{id}/target", h.SetTarget).Methods("PUT")
	r.HandleFunc("/goals/{id}/accounts/{accountID}", h.SetAllocation).Methods("PUT")
	r.HandleFunc("/goals/{id}/accounts/{accountID}", h.DeleteAllocation).Methods("DELETE")
}

// ownerQuery returns ?owner=<id>, or nil for every owner.
func ownerQuery(w http.ResponseWriter, r *http.Request) (*int, bool) {
	v := r.URL.Query().Get("owner")
	if v == "" {
		return nil, true
	}
	id, err := strconv.Atoi(v)
	if err != nil || id <= 0 {
		http.Error(w, "invalid owner id", http.StatusBadRequest)
		return nil, false
	}
	return &id, true
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (int, bool) {
	id, err := strconv.Atoi(mux.Vars(r)[name])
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

func (h *Handler) Trend(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ownerID, ok := ownerQuery(w, r)
	if !ok {
		return
	}
	points, err := h.service.Trend(ctx, ownerID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, points)
}

func (h *Handler) ListGoals(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ownerID, ok := ownerQuery(w, r)
	if !ok {
		return
	}
	list, err := h.service.ListGoals(ctx, ownerID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, list)
}

func (h *Handler) CreateGoal(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var req GoalRequest
	if !decodeBody(w, r, &req) {
		return
	}
	id, err := h.service.CreateGoal(ctx, req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func (h *Handler) GoalLinks(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	links, err := h.service.ListGoalLinks(ctx, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, links)
}

func (h *Handler) DeleteGoal(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.service.DeleteGoal(ctx, id); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func (h *Handler) SetTarget(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req TargetRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := h.service.SetTarget(ctx, id, req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func (h *Handler) SetAllocation(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	accountID, ok := pathID(w, r, "accountID")
	if !ok {
		return
	}
	var req AllocationRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := h.service.SetAllocation(ctx, id, accountID, req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func (h *Handler) DeleteAllocation(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	accountID, ok := pathID(w, r, "accountID")
	if !ok {
		return
	}
	if err := h.service.DeleteAllocation(ctx, id, accountID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}

func (h *Handler) SetAssetGoal(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req AssetGoalRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := h.service.SetAssetGoal(ctx, id, req); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, map[string]int{"id": id})
}
