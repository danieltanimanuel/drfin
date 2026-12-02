package dashboard

import (
	"net/http"
	"time"
)

// monthFromRequest returns the first day of ?month=YYYY-MM, defaulting to the
// current month. On a bad value it writes a 400 and returns ok=false.
func monthFromRequest(w http.ResponseWriter, r *http.Request) (time.Time, bool) {
	now := time.Now()
	loc := now.Location()
	v := r.URL.Query().Get("month")
	if v == "" {
		return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc), true
	}
	m, err := time.ParseInLocation("2006-01", v, loc)
	if err != nil {
		http.Error(w, "invalid month", http.StatusBadRequest)
		return time.Time{}, false
	}
	return m, true
}