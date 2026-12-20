package bucketlist

import "errors"

const (
	StageSaving  = "Saving"
	StageWaiting = "Waiting"
	StageBought  = "Bought"
	StageDropped = "Dropped"
)

var (
	ErrItemNotFound = errors.New("bucket list item not found")
	ErrGoalTaken    = errors.New("this goal is already linked to another item")
)

// Item is one thing to buy or do. Money amounts are 2-decimal rupiah strings, empty
// when unknown. Saved and Percent need a linked goal; Remaining and Monthly are set
// only for items being saved for.
type Item struct {
	ID         int    `json:"id"`
	OwnerID    int    `json:"owner_id"` // 0 = whole family
	Name       string `json:"name"`
	Category   string `json:"category"`
	Stage      string `json:"stage"`
	Price      string `json:"price"`
	TargetDate string `json:"target_date"` // YYYY-MM-DD, empty = none
	Note       string `json:"note"`
	GoalID     int    `json:"goal_id"` // 0 = none
	ClosedOn   string `json:"closed_on"`

	GoalName  string `json:"goal_name"`
	Saved     string `json:"saved"`
	Percent   string `json:"percent"`
	Remaining string `json:"remaining"`
	Monthly   string `json:"monthly"`
	DaysLeft  int    `json:"days_left"` // negative = overdue; only with a TargetDate
	Soon      bool   `json:"soon"`
}

// GoalOption is a goal an item can be linked to.
type GoalOption struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Page is the whole menu: open items first, with totals over the open items.
type Page struct {
	Items    []Item       `json:"items"`
	Goals    []GoalOption `json:"goals"`
	DueSoon  string       `json:"due_soon"`
	ToSave   string       `json:"to_save"`
	Monthly  string       `json:"monthly"`
	Waiting  string       `json:"waiting"`
	Unpriced int          `json:"unpriced"` // open items without a price, not in the totals
}

type ItemRequest struct {
	OwnerID    int    `json:"owner_id"` // 0 = whole family
	Name       string `json:"name"`
	Category   string `json:"category"`
	Stage      string `json:"stage"` // Saving or Waiting
	Price      string `json:"price"`
	TargetDate string `json:"target_date"`
	Note       string `json:"note"`
	GoalID     int    `json:"goal_id"`
}

type StageRequest struct {
	Stage string `json:"stage"`
}

// itemRow is a validated ItemRequest; nil is stored as NULL.
type itemRow struct {
	OwnerID    *int
	Name       string
	Category   string
	Stage      string
	Price      *string
	TargetDate *string
	Note       *string
	GoalID     *int
}
