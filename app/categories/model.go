package categories

type Category struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Budget is the monthly expense budget of one category. Amount is a 2-decimal string.
type Budget struct {
	CategoryID   int
	CategoryName string
	Amount       string
}