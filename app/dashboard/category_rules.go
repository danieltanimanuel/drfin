package dashboard

import (
	"context"
	"drfin/app/categories"
	"drfin/app/categoryrules"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
)

// CategoryRules renders the rule config popup.
func (h *Handler) CategoryRules(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	rules, err := h.categoryRuleService.List(ctx)
	if err != nil {
		http.Error(w, "failed to load rules", http.StatusInternalServerError)
		return
	}
	all, err := h.categoryService.GetAllCategories()
	if err != nil {
		http.Error(w, "Failed to load categories", http.StatusInternalServerError)
		return
	}

	// The last row, with ID 0, is the "new rule" row.
	var data struct {
		Rules      []categoryrules.Record
		Categories []categories.Category
	}
	data.Rules = append(rules, categoryrules.Record{Field: "description", Type: "contains", Active: true})
	for _, c := range all {
		if c.Name != "Unknown" {
			data.Categories = append(data.Categories, c)
		}
	}

	if err := h.renderer.Render(w, "dashboard/templates/", "category_rules.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// CategoryRulesPreview lists the Unknown Expenses the active rules would categorize.
func (h *Handler) CategoryRulesPreview(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	ownerID, ok := ownerFromRequest(w, r)
	if !ok {
		return
	}
	proposals, err := h.categoryRuleService.Preview(ctx, ownerID)
	if err != nil {
		http.Error(w, "failed to preview rules", http.StatusInternalServerError)
		return
	}
	if err := h.renderer.Render(w, "dashboard/templates/", "category_rules_preview.html", proposals); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// CategoryRulesHistory lists past runs.
func (h *Handler) CategoryRulesHistory(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	runs, err := h.categoryRuleService.ListRuns(ctx)
	if err != nil {
		http.Error(w, "failed to load history", http.StatusInternalServerError)
		return
	}
	list, err := h.ownerRepository.List()
	if err != nil {
		http.Error(w, "failed to load owners", http.StatusInternalServerError)
		return
	}
	names := make(map[int]string, len(list))
	for _, o := range list {
		names[o.ID] = o.DisplayName()
	}

	type row struct {
		categoryrules.Run
		Owner string
	}
	data := make([]row, 0, len(runs))
	for _, run := range runs {
		owner := "All"
		if run.OwnerID != nil {
			owner = names[*run.OwnerID]
		}
		data = append(data, row{Run: run, Owner: owner})
	}

	if err := h.renderer.Render(w, "dashboard/templates/", "category_rules_history.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// CategoryRulesRun lists the transactions one run changed.
func (h *Handler) CategoryRulesRun(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil {
		http.Error(w, "Invalid ID", http.StatusBadRequest)
		return
	}
	items, err := h.categoryRuleService.ListRunItems(ctx, id)
	if err != nil {
		http.Error(w, "failed to load run", http.StatusInternalServerError)
		return
	}
	data := struct {
		Title string
		Items []categoryrules.RunItem
	}{"Updated transactions", items}

	if err := h.renderer.Render(w, "dashboard/templates/", "category_rules_run.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
