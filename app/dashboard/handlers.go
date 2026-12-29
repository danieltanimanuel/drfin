package dashboard

import (
	"context"
	"drfin/app/accounts"
	"drfin/app/categories"
	"drfin/app/categoryrules"
	"drfin/app/owners"
	"drfin/app/transactions"
	"drfin/app/transactiontypes"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

type Handler struct {
	accountService     *accounts.Service
	transactionService *transactions.Service
	categoryService    *categories.Service
	transactionTypeService *transactiontypes.Service
	ownerRepository    *owners.Repository
	categoryRuleService *categoryrules.Service
	renderer           Renderer
}

type Renderer interface {
	Render(w http.ResponseWriter, templatePath string, templateName string, data interface{}) error
}

func NewHandler(
    accountService *accounts.Service,
    transactionService *transactions.Service,
    categoryService *categories.Service,
    transactionTypeService *transactiontypes.Service,
	ownerRepository    *owners.Repository,
	categoryRuleService *categoryrules.Service,
    r Renderer,
) *Handler {
    return &Handler{
        accountService:         accountService,
        transactionService:      transactionService,
        categoryService:         categoryService,
        transactionTypeService: transactionTypeService,
		ownerRepository:        ownerRepository,
		categoryRuleService:    categoryRuleService,
        renderer:                r,
    }
}

func (h *Handler) RegisterHandler(router *mux.Router) {
	router.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
	})
	router.HandleFunc("/dashboard", h.Dashboard)
	router.HandleFunc("/dashboard/accounts", h.AccountsGrid)
	router.HandleFunc("/dashboard/accounts/new", h.AccountCreateForm).Methods("GET")
	router.HandleFunc("/dashboard/overview", h.OverviewGrid)
	router.HandleFunc("/dashboard/cashflow", h.CashflowGrid)
	router.HandleFunc("/dashboard/savings", h.SavingsGrid)
	router.HandleFunc("/dashboard/pie", h.PieGrid)
	router.HandleFunc("/dashboard/categories", h.GetExpenseCategoryAggregates)
	router.HandleFunc("/dashboard/categories/{id}/budget", h.SetCategoryBudget).Methods("PUT")
	router.HandleFunc("/dashboard/transactions", h.TransactionsGrid)
	router.HandleFunc("/dashboard/uncategorized", h.UncategorizedList).Methods("GET")
	router.HandleFunc("/dashboard/sort-card", h.SortCard).Methods("GET")
	router.HandleFunc("/dashboard/category-config", h.CategoryConfig).Methods("GET")
	router.HandleFunc("/dashboard/account-config", h.AccountConfig).Methods("GET")
	router.HandleFunc("/dashboard/account-config/form", h.AccountConfigForm).Methods("GET")
	router.HandleFunc("/dashboard/category-rules", h.CategoryRules).Methods("GET")
	router.HandleFunc("/dashboard/category-rules/preview", h.CategoryRulesPreview).Methods("GET")
	router.HandleFunc("/dashboard/category-rules/runs", h.CategoryRulesHistory).Methods("GET")
	router.HandleFunc("/dashboard/category-rules/runs/{id}", h.CategoryRulesRun).Methods("GET")
	router.HandleFunc(
		"/dashboard/transactions/new",
		h.CreateTransactionForm,
	).Methods("GET")
	router.HandleFunc("/dashboard/transactions/{id}/edit", h.EditTransactionForm)
	router.HandleFunc("/dashboard/transactions/{id}", h.UpdateTransactionCategory).Methods("PUT")
	router.HandleFunc(
		"/dashboard/transactions/{id}/cancel",
		h.CancelTransaction,
	).Methods("POST")
}

// ----------------------
// Dashboard shell
// ----------------------
func (h *Handler) Dashboard(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := ownerFromRequest(w, r)
	if !ok {
		return
	}

	list, err := h.ownerRepository.List()
	if err != nil {
		log.Printf("Error loading owners: %v", err)
		http.Error(w, "failed to load owners", http.StatusInternalServerError)
		return
	}

	month, ok := monthFromRequest(w, r)
	if !ok {
		return
	}

	view := ShellView{Owners: list, IsAll: ownerID == nil, SelectedName: "All", SelectedMonth: month.Format("2006-01"), IsAssets: r.URL.Query().Get("view") == "assets", IsSchedule: r.URL.Query().Get("view") == "schedule", IsBucket: r.URL.Query().Get("view") == "bucket"}
	if ownerID != nil {
		view.SelectedOwnerID = *ownerID
		found := false
		for _, o := range list {
			if o.ID == *ownerID {
				view.SelectedName = o.DisplayName()
				found = true
				break
			}
		}
		if !found {
			http.Error(w, "owner not found", http.StatusNotFound)
			return
		}
	}

	// ... existing code ... (render call unchanged)

	// Just render the shell (AJAX will load grids)
	err = h.renderer.Render(w, "dashboard/templates/", "dashboard.html", view)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ----------------------
// Accounts Grid
// ----------------------
func (h *Handler) AccountsGrid(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := ownerFromRequest(w, r); if !ok { return }

	var data AccountsView
	scope := ownerID
	if ownerID == nil {
		// All view: show one owner's accounts at a time, with arrows to switch.
		list, err := h.ownerRepository.List()
		if err != nil {
			http.Error(w, "failed to load owners", http.StatusInternalServerError)
			return
		}
		if len(list) > 0 {
			picked, ok := accountOwnerFromRequest(w, r)
			if !ok {
				return
			}
			idx := 0
			for i, o := range list {
				if o.ID == picked {
					idx = i
				}
			}
			data.ShowSwitcher = true
			data.OwnerName = list[idx].DisplayName()
			data.PrevOwnerID = list[(idx-1+len(list))%len(list)].ID
			data.NextOwnerID = list[(idx+1)%len(list)].ID
			id := list[idx].ID
			scope = &id
		}
	}

	accountsInq, err := h.accountService.GetOpenAccounts(scope)
	if err != nil {
		http.Error(w, "failed to load accounts", http.StatusInternalServerError)
		return
	}

	data.Blocks = buildOverview(time.Now(), new(big.Rat), new(big.Rat), accountsInq).Blocks
	data.Sections = buildAccountSections(accountsInq)
	err = h.renderer.Render(w, "dashboard/templates/", "accounts_grid.html", data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
// ----------------------
// Pie Grid (JSON only)
// ----------------------
func (h *Handler) PieGrid(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := ownerFromRequest(w, r); if !ok { return }
	accountsInq, err := h.accountService.GetAllAccounts(ownerID)
	if err != nil {
		http.Error(w, "failed to load pie data", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(accountsInq); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// ----------------------
// Transactions Grid
// ----------------------
func (h *Handler) TransactionsGrid(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	ownerID, ok := ownerFromRequest(w, r); if !ok { return }
	month, ok := monthFromRequest(w, r)
	if !ok {
		return
	}
	
	accountID, ok := accountFilterFromRequest(w, r)
	if !ok {
		return
	}

	allDays, err := h.transactionService.GetAllTransactions(ctx, ownerID)
	if err != nil {
		http.Error(w, "failed to load transactions", http.StatusInternalServerError)
		return
	}
	if err := h.labelOwners(allDays, ownerID == nil); err != nil {
		http.Error(w, "failed to load owners", http.StatusInternalServerError)
		return
	}
	accountList, err := h.accountFilterList(ownerID)
	if err != nil {
		http.Error(w, "failed to load accounts", http.StatusInternalServerError)
		return
	}

	view := buildTransactionsView(month, allDays, r.URL.Query().Get("days"), r.URL.Query().Get("category"), accountID, accountList, r.URL.Query().Get("view") != "list")
	err = h.renderer.Render(w, "dashboard/templates/", "transactions_grid.html", view)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// UncategorizedList renders every Expense still at category "Unknown", across all months.
func (h *Handler) UncategorizedList(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	ownerID, ok := ownerFromRequest(w, r)
	if !ok {
		return
	}

	days, err := h.transactionService.GetAllTransactions(ctx, ownerID)
	if err != nil {
		http.Error(w, "failed to load transactions", http.StatusInternalServerError)
		return
	}
	if ownerID == nil {
		if err := h.labelOwners(days, true); err != nil {
			http.Error(w, "failed to load owners", http.StatusInternalServerError)
			return
		}
	}

	all, err := h.categoryService.GetAllCategories()
	if err != nil {
		http.Error(w, "Failed to load categories", http.StatusInternalServerError)
		return
	}

	var data struct {
		Transactions []transactions.TransactionDTO
		Categories   []categories.Category
	}
	for _, c := range all {
		if c.Name != "Unknown" {
			data.Categories = append(data.Categories, c)
		}
	}
	for _, day := range days {
		for _, t := range day.Transactions {
			if t.Type.Name == "Expense" && t.Category.Name == "Unknown" {
				data.Transactions = append(data.Transactions, t)
			}
		}
	}

	if err := h.renderer.Render(w, "dashboard/templates/", "uncategorized_list.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// SortCard renders the phone card for expenses still at category "Unknown", across all months.
func (h *Handler) SortCard(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	ownerID, ok := ownerFromRequest(w, r)
	if !ok {
		return
	}

	days, err := h.transactionService.GetAllTransactions(ctx, ownerID)
	if err != nil {
		http.Error(w, "failed to load transactions", http.StatusInternalServerError)
		return
	}
	if ownerID == nil {
		if err := h.labelOwners(days, true); err != nil {
			http.Error(w, "failed to load owners", http.StatusInternalServerError)
			return
		}
	}

	all, err := h.categoryService.GetAllCategories()
	if err != nil {
		http.Error(w, "failed to load categories", http.StatusInternalServerError)
		return
	}
	names := make([]string, 0, len(all))
	for _, c := range all {
		names = append(names, c.Name)
	}

	if err := h.renderer.Render(w, "dashboard/templates/", "sort_card.html", buildSortCard(days, names)); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// GetTransactionAccountGroups handles GET requests to retrieve all transaction accountgroups
func (h *Handler) GetAllAcounts(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := ownerFromRequest(w, r); if !ok { return }
	accountsInq, err := h.accountService.GetAllAccounts(ownerID)
	if err != nil {
		http.Error(w, "Failed to retrieve accounts", http.StatusInternalServerError)
		return
	}

	jsonData, err := json.Marshal(accountsInq)
	if err != nil {
		http.Error(w, "Failed to encode accounts", http.StatusInternalServerError)
		return
	}

	data := accounts.AccountPage{
		Accounts:     accountsInq,
		AccountsJSON: template.JS(jsonData), // mark safe for template
	}

	// Decide template based on HTMX header
	var templateName string
	if r.Header.Get("HX-Request") == "true" {
		templateName = "list_partial.html"
	} else {
		templateName = "list_full.html"
	}
	templatePath := "dashboard/templates/"

	log.Println(accountsInq)
	err = h.renderer.Render(w, templatePath, templateName, data)
	if err != nil {
		log.Printf("Template execution error: %v", err)
		http.Error(w, "Something error :(", http.StatusInternalServerError)
	}
}



func (h *Handler) EditTransactionForm(w http.ResponseWriter, r *http.Request) {
	idStr := mux.Vars(r)["id"]
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid ID", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	txn, err := h.transactionService.GetTransactionByIDDTO(ctx, id)
	if err != nil {
		http.Error(w, "Transaction not found", http.StatusNotFound)
		return
	}

	ownerID, err := h.accountService.GetAccountOwnerID(txn.Account.ID)
	if err != nil {
		http.Error(w, "Failed to resolve owner", http.StatusInternalServerError)
		return
	}

	categories, err := h.categoryService.GetAllCategories()
	if err != nil {
		http.Error(w, "Failed to load categories", http.StatusInternalServerError)
		return
	}

	// Keep the closed accounts this transaction already uses, so saving does not move it to another account.
	keepIDs := []int{txn.Account.ID}
	if txn.AccountDest != nil {
		keepIDs = append(keepIDs, txn.AccountDest.ID)
	}
	accounts, err := h.accountService.GetOpenAccounts(&ownerID, keepIDs...)
	if err != nil {
		http.Error(w, "Failed to load accounts", http.StatusInternalServerError)
		return
	}

	transactionTypes, err := h.transactionTypeService.GetAllTransactionTypes()
	if err != nil {
		http.Error(w, "Failed to load transaction types", http.StatusInternalServerError)
		return
	}

	data := EditTransactionView{
		Transaction: txn,
		Categories:  categories,
		Accounts:    accounts,
    	TransactionTypes: transactionTypes,
    	OwnerID: ownerID,
	}

	err = h.renderer.Render(
		w,
		"dashboard/templates/",
		"transaction_edit_item.html",
		data,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (h *Handler) UpdateTransactionCategory(w http.ResponseWriter, r *http.Request) {
	idStr := mux.Vars(r)["id"]
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid ID", http.StatusBadRequest)
		return
	}

	var payload struct {
		Type        string `json:"type"`
		Category    string `json:"category"`
		Account     string `json:"account"`
		AccountDest string `json:"account_dest"`
		TradeDate   *time.Time `json:"trade_date"`  // UPDATED
		Amount      string     `json:"amount"`      // UPDATED
		Description *string    `json:"description"` // UPDATED
	}

	err = json.NewDecoder(r.Body).Decode(&payload)
	if err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	category := payload.Category

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	dto := transactions.UpdateTransactionDTO{
		Category: &category,
		Account:  &payload.Account,
		AccountDest: &payload.AccountDest,
		Type: &payload.Type,
		TradeDate:   payload.TradeDate,   // UPDATED
		Description: payload.Description, // UPDATED
	}

		if payload.Amount != "" { // UPDATED
		norm, err := accounts.NormalizeAmount(payload.Amount) // UPDATED
		if err != nil { // UPDATED
			http.Error(w, err.Error(), http.StatusBadRequest) // UPDATED
			return // UPDATED
		} // UPDATED
		amount, ok := new(big.Float).SetString(norm) // UPDATED
		if !ok { // UPDATED
			http.Error(w, "Invalid amount", http.StatusBadRequest) // UPDATED
			return // UPDATED
		} // UPDATED
		dto.Amount = amount // UPDATED
	} // UPDATED

	_, err = h.transactionService.UpdateTransaction(ctx, id, dto)
	if err != nil {
		if errors.Is(err, transactions.ErrInvalidEdit) { // UPDATED: show the validation message
			http.Error(w, err.Error(), http.StatusBadRequest) // UPDATED
			return // UPDATED
		} // UPDATED
		http.Error(w, "Failed to update", http.StatusInternalServerError)
		return
	}

	// Re-render full grouped transactions grid
	h.TransactionsGrid(w, r)
}

func (h *Handler) GetExpenseCategoryAggregates(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ownerID, ok := ownerFromRequest(w, r); if !ok { return }
	month, ok := monthFromRequest(w, r)
	if !ok {
		return
	}
	from, to := monthRange(month)
	toEnd := time.Date(to.Year(), to.Month(), to.Day(), 23, 59, 59, 0, to.Location())

	expenseTotals, err := h.transactionService.GetExpenseCategoryAggregates(ctx, from, toEnd, ownerID)
	if err != nil {
		http.Error(w, "Failed to load category summary", 500)
		return
	}

	cats, err := h.categoryService.GetAllCategories()
	if err != nil {
		http.Error(w, "Failed to load categories", 500)
		return
	}
	budgets, err := h.categoryService.GetBudgets()
	if err != nil {
		http.Error(w, "Failed to load budgets", 500)
		return
	}

	err = h.renderer.Render(w, "dashboard/templates/", "categories_grid.html",
		buildCategoryBreakdown(from, to, expenseTotals, cats, budgets))
	if err != nil {
		http.Error(w, err.Error(), 500)
	}
}

// SetCategoryBudget sets the monthly budget of a category. An empty or zero
// amount removes it. Budgets are shared by all owners.
func (h *Handler) SetCategoryBudget(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(mux.Vars(r)["id"])
	if err != nil || id <= 0 {
		http.Error(w, "invalid category id", http.StatusBadRequest)
		return
	}

	var payload struct {
		Amount string `json:"amount"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&payload); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	amount := strings.TrimSpace(payload.Amount)
	if amount == "" {
		if err := h.categoryService.DeleteBudget(id); err != nil {
			http.Error(w, "failed to remove budget", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	norm, err := accounts.NormalizeAmount(amount)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	value, ok := new(big.Rat).SetString(norm)
	if !ok || value.Sign() < 0 {
		http.Error(w, "budget must be zero or a positive amount", http.StatusBadRequest)
		return
	}

	if value.Sign() == 0 {
		if err := h.categoryService.DeleteBudget(id); err != nil {
			http.Error(w, "failed to remove budget", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if _, err := h.categoryService.GetCategoryByID(id); err != nil {
		http.Error(w, "category not found", http.StatusNotFound)
		return
	}
	if err := h.categoryService.SetBudget(id, norm); err != nil {
		http.Error(w, "failed to save budget", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) CreateTransactionForm(
	w http.ResponseWriter,
	r *http.Request,
) {
	categories, err := h.categoryService.GetAllCategories()
	if err != nil {
		http.Error(w, "failed categories", 500)
		return
	}

	ownerID, ok := ownerFromRequest(w, r); if !ok { return }
	if ownerID == nil {
		http.Error(w, "owner required", http.StatusBadRequest)
		return
	}
	accounts, err := h.accountService.GetOpenAccounts(ownerID)

	data := CreateTransactionView{
		Categories: categories,
		Accounts:   accounts,
	}

	err = h.renderer.Render(
		w,
		"dashboard/templates/",
		"transaction_create.html",
		data,
	)

	if err != nil {
		http.Error(w, err.Error(), 500)
	}
}

func (h *Handler) CancelTransaction(w http.ResponseWriter, r *http.Request) {

	idStr := mux.Vars(r)["id"]
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	err = h.transactionService.CancelTransaction(ctx, id)
	if err != nil {
		switch {
		case errors.Is(err, transactions.ErrTransactionNotFound):
			http.Error(w, "transaction not found", http.StatusNotFound)
		case errors.Is(err, transactions.ErrAlreadyCancelled):
			http.Error(w, "transaction is already cancelled", http.StatusConflict)
		case errors.Is(err, transactions.ErrHasReceivable), errors.Is(err, transactions.ErrHasAsset):
			http.Error(w, err.Error(), http.StatusConflict)
		case errors.Is(err, transactions.ErrCancelNotSupported):
			http.Error(w, "cancel is not supported for this transaction type", http.StatusUnprocessableEntity)
		default:
			log.Printf("Error cancelling transaction %d: %v", id, err)
			http.Error(w, "failed to cancel transaction", http.StatusInternalServerError)
		}
		return
	}

	w.WriteHeader(http.StatusOK)
}
