package schedule

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
)

type Renderer interface {
	Render(w http.ResponseWriter, templatePath string, templateName string, data interface{}) error
}

type Handler struct {
	service  *Service
	renderer Renderer
}

func NewHandler(service *Service, r Renderer) *Handler {
	return &Handler{service: service, renderer: r}
}

const templateDir = "dashboard/templates/"

func (h *Handler) RegisterHandler(r *mux.Router) {
	r.HandleFunc("/schedule/sync", h.sync).Methods("POST")
	r.HandleFunc("/schedule/rules", h.createRule).Methods("POST")
	r.HandleFunc("/schedule/rules/{id:[0-9]+}", h.deleteRule).Methods("DELETE")
	r.HandleFunc("/dashboard/schedule/upcoming", h.upcoming).Methods("GET")
	r.HandleFunc("/dashboard/schedule/period", h.period).Methods("GET")
	r.HandleFunc("/dashboard/schedule/rules", h.rules).Methods("GET")
	r.HandleFunc("/dashboard/schedule/calendars", h.calendars).Methods("GET")
	r.HandleFunc("/schedule/calendars", h.saveCalendars).Methods("PUT")
}

func (h *Handler) sync(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	var ids []int
	for _, v := range r.URL.Query()["owner"] {
		id, err := strconv.Atoi(v)
		if err != nil || id <= 0 {
			http.Error(w, "invalid owner id", http.StatusBadRequest)
			return
		}
		ids = append(ids, id)
	}
	results, err := h.service.Sync(ctx, ids)
	if err != nil && results == nil {
		http.Error(w, fmt.Sprintf("calendar sync failed: %v", err), http.StatusInternalServerError)
		return
	}
	failed := err != nil
	for _, res := range results {
		if !res.OK {
			failed = true
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if failed {
		w.WriteHeader(http.StatusInternalServerError)
	}
	if err := json.NewEncoder(w).Encode(results); err != nil {
		log.Printf("Error encoding calendar sync results: %v", err)
	}
}

func (h *Handler) upcoming(w http.ResponseWriter, r *http.Request) {
	view, err := h.service.Upcoming(r.Context(), time.Now())
	if err != nil {
		log.Printf("Error loading upcoming schedule: %v", err)
		http.Error(w, "failed to load schedule", http.StatusInternalServerError)
		return
	}
	h.render(w, "schedule_upcoming.html", view)
}

func (h *Handler) period(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var ownerID *int
	if v := q.Get("owner"); v != "" {
		id, err := strconv.Atoi(v)
		if err != nil || id <= 0 {
			http.Error(w, "invalid owner id", http.StatusBadRequest)
			return
		}
		ownerID = &id
	}
	now := time.Now()
	anchor := now
	if v := q.Get("date"); v != "" {
		d, err := time.ParseInLocation("2006-01-02", v, loc)
		if err != nil {
			http.Error(w, "invalid date", http.StatusBadRequest)
			return
		}
		anchor = d
	}
	view, err := h.service.Period(r.Context(), q.Get("period"), anchor, ownerID, now)
	if err != nil {
		log.Printf("Error loading schedule period: %v", err)
		http.Error(w, "failed to load schedule", http.StatusInternalServerError)
		return
	}
	h.render(w, "schedule_period.html", view)
}

type rulesView struct {
	Rules      []Rule
	Categories []Category
}

func (h *Handler) rules(w http.ResponseWriter, r *http.Request) {
	rules, err := h.service.Rules(r.Context())
	if err == nil {
		var cats []Category
		cats, err = h.service.Categories(r.Context())
		if err == nil {
			h.render(w, "schedule_rules.html", rulesView{Rules: rules, Categories: cats})
			return
		}
	}
	log.Printf("Error loading activity rules: %v", err)
	http.Error(w, "failed to load activity rules", http.StatusInternalServerError)
}

func (h *Handler) createRule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keyword    string `json:"keyword"`
		CategoryID int    `json:"category_id"`
		Priority   int    `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := h.service.CreateRule(r.Context(), in.Keyword, in.CategoryID, in.Priority); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) deleteRule(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(mux.Vars(r)["id"])
	if err := h.service.DeleteRule(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) calendars(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	list, err := h.service.CalendarChoices(ctx)
	if err != nil {
		log.Printf("Error loading calendar choices: %v", err)
		http.Error(w, "failed to load calendars", http.StatusInternalServerError)
		return
	}
	h.render(w, "schedule_calendars.html", list)
}

func (h *Handler) saveCalendars(w http.ResponseWriter, r *http.Request) {
	ownerID, err := strconv.Atoi(r.URL.Query().Get("owner"))
	if err != nil || ownerID <= 0 {
		http.Error(w, "invalid owner id", http.StatusBadRequest)
		return
	}
	var in []CalendarSource
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := h.service.SaveSources(r.Context(), ownerID, in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) render(w http.ResponseWriter, name string, data any) {
	if err := h.renderer.Render(w, templateDir, name, data); err != nil {
		log.Printf("Error rendering %s: %v", name, err)
		http.Error(w, "failed to render", http.StatusInternalServerError)
	}
}
