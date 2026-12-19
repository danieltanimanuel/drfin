package dashboard

import (
	"drfin/app/accounts"
	"drfin/app/owners"
	"log"
	"net/http"
	"strconv"
)

type accountConfigItem struct {
	accounts.AccountConfigRow
	OwnerName string
}

type accountConfigView struct {
	Owners          []owners.Owner
	SelectedOwnerID int // 0 = all owners
	Accounts        []accountConfigItem
}

type accountGroupOption struct {
	ID   int
	Name string
}

// Seeded account_groups, the same fixed list as account_create.html.
var accountGroupOptions = []accountGroupOption{
	{1, "Cash"}, {2, "Debit"}, {3, "Credit"}, {4, "E-Money"},
	{5, "E-Wallet"}, {6, "Debt"}, {7, "Loan"}, {8, "Saving"},
}

type accountConfigFormView struct {
	Owners          []owners.Owner
	SelectedOwnerID int
	Groups          []accountGroupOption
	Account         *accountConfigItem // nil = new account
}

// accountConfigData loads the owners and the accounts of one owner (nil = all).
func (h *Handler) accountConfigData(ownerID *int) ([]owners.Owner, []accountConfigItem, error) {
	list, err := h.ownerRepository.List()
	if err != nil {
		return nil, nil, err
	}
	names := make(map[int]string, len(list))
	for _, o := range list {
		names[o.ID] = o.DisplayName()
	}
	rows, err := h.accountService.ListAccountConfig(ownerID)
	if err != nil {
		return nil, nil, err
	}
	items := make([]accountConfigItem, 0, len(rows))
	for _, a := range rows {
		items = append(items, accountConfigItem{AccountConfigRow: a, OwnerName: names[a.OwnerID]})
	}
	return list, items, nil
}

// AccountConfig renders the account list popup, filtered by ?owner=<id>.
func (h *Handler) AccountConfig(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := ownerFromRequest(w, r)
	if !ok {
		return
	}
	list, items, err := h.accountConfigData(ownerID)
	if err != nil {
		log.Printf("Error loading account config: %v", err)
		http.Error(w, "Failed to load accounts", http.StatusInternalServerError)
		return
	}
	view := accountConfigView{Owners: list, Accounts: items}
	if ownerID != nil {
		view.SelectedOwnerID = *ownerID
	}
	if err := h.renderer.Render(w, "dashboard/templates/", "account_config.html", view); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// AccountConfigForm renders the edit form for ?id=<id>, or the add form without it.
func (h *Handler) AccountConfigForm(w http.ResponseWriter, r *http.Request) {
	ownerID, ok := ownerFromRequest(w, r)
	if !ok {
		return
	}
	id := 0
	if v := r.URL.Query().Get("id"); v != "" {
		var err error
		if id, err = strconv.Atoi(v); err != nil || id <= 0 {
			http.Error(w, "invalid account id", http.StatusBadRequest)
			return
		}
	}

	list, items, err := h.accountConfigData(nil)
	if err != nil {
		log.Printf("Error loading account form: %v", err)
		http.Error(w, "Failed to load account", http.StatusInternalServerError)
		return
	}
	view := accountConfigFormView{Owners: list, Groups: accountGroupOptions}
	if ownerID != nil {
		view.SelectedOwnerID = *ownerID
	}
	if id > 0 {
		for i := range items {
			if items[i].ID == id {
				view.Account = &items[i]
				break
			}
		}
		if view.Account == nil {
			http.Error(w, "account not found", http.StatusNotFound)
			return
		}
	}
	if err := h.renderer.Render(w, "dashboard/templates/", "account_config_form.html", view); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
