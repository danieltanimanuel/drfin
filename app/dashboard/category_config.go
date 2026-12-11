package dashboard

import (
	"log"
	"net/http"
)

// CategoryConfig renders the category list popup.
func (h *Handler) CategoryConfig(w http.ResponseWriter, r *http.Request) {
	all, err := h.categoryService.GetAllCategories()
	if err != nil {
		log.Printf("Error loading categories: %v", err)
		http.Error(w, "Failed to load categories", http.StatusInternalServerError)
		return
	}

	if err := h.renderer.Render(w, "dashboard/templates/", "category_config.html", all); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
