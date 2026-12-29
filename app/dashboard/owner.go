package dashboard

import (
	"drfin/app/owners"
	"drfin/app/transactions"
	"net/http"
	"sort"
	"strconv"
)

const defaultOwnerID = 1

// ownerFromRequest returns ?owner=<id>. No parameter means "All owners" and
// returns a nil pointer. On a bad value it writes a 400 and returns ok=false.
func ownerFromRequest(w http.ResponseWriter, r *http.Request) (*int, bool) {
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

// accountOwnerFromRequest returns ?account_owner=<id>, or 0 when absent.
func accountOwnerFromRequest(w http.ResponseWriter, r *http.Request) (int, bool) {
	v := r.URL.Query().Get("account_owner")
	if v == "" {
		return 0, true
	}
	id, err := strconv.Atoi(v)
	if err != nil || id <= 0 {
		http.Error(w, "invalid account owner id", http.StatusBadRequest)
		return 0, false
	}
	return id, true
}

// accountFilterFromRequest returns ?account=<id>, or 0 when absent.
func accountFilterFromRequest(w http.ResponseWriter, r *http.Request) (int, bool) {
	v := r.URL.Query().Get("account")
	if v == "" {
		return 0, true
	}
	id, err := strconv.Atoi(v)
	if err != nil || id <= 0 {
		http.Error(w, "invalid account id", http.StatusBadRequest)
		return 0, false
	}
	return id, true
}

// accountFilterList lists the owner's accounts, closed ones included, for the
// account filter. With no owner (All) the labels start with the owner's name.
func (h *Handler) accountFilterList(ownerID *int) ([]AccountOptionView, error) {
	accs, err := h.accountService.GetAllAccounts(ownerID)
	if err != nil {
		return nil, err
	}
	names := make(map[int]string)
	if ownerID == nil {
		list, err := h.ownerRepository.List()
		if err != nil {
			return nil, err
		}
		for _, o := range list {
			names[o.ID] = o.DisplayName() + " · "
		}
	}
	options := make([]AccountOptionView, 0, len(accs))
	for _, a := range accs {
		options = append(options, AccountOptionView{ID: a.ID, Label: names[a.OwnerID] + a.Name})
	}
	sort.SliceStable(options, func(i, j int) bool { return options[i].Label < options[j].Label })
	return options, nil
}

// labelOwners sets OwnerName, looked up through the account: on every transaction
// when all is true, otherwise only on transfers between two owners. Those transfers
// also get DestOwnerName.
func (h *Handler) labelOwners(days []transactions.DailyTransactionsDTO, all bool) error {
	list, err := h.ownerRepository.List()
	if err != nil {
		return err
	}
	names := make(map[int]string, len(list))
	for _, o := range list {
		names[o.ID] = o.DisplayName()
	}
	accs, err := h.accountService.GetAllAccounts(nil)
	if err != nil {
		return err
	}
	ownerOf := make(map[int]int, len(accs))
	for _, a := range accs {
		ownerOf[a.ID] = a.OwnerID
	}
	for i := range days {
		for j := range days[i].Transactions {
			t := &days[i].Transactions[j]
			owner := ownerOf[t.Account.ID]
			crossOwner := t.AccountDest != nil && ownerOf[t.AccountDest.ID] != owner
			if all || crossOwner {
				t.OwnerName = names[owner]
			}
			if crossOwner {
				t.DestOwnerName = names[ownerOf[t.AccountDest.ID]]
			}
		}
	}
	return nil
}

// ShellView is the data for dashboard.html.
type ShellView struct {
	Owners          []owners.Owner
	IsAll           bool
	SelectedOwnerID int // only meaningful when IsAll is false
	SelectedName    string
	SelectedMonth   string // YYYY-MM
	IsAssets        bool   // ?view=assets
	IsSchedule      bool   // ?view=schedule
	IsBucket        bool   // ?view=bucket
}