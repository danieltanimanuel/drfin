package assets

import (
	"context"
	"fmt"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"drfin/app/accounts"
)

const (
	CouponUpcoming    = "Upcoming"
	CouponDue         = "Due"
	CouponNotReceived = "Not received"
	CouponReceived    = "Received"

	dateLayout = "2006-01-02"

	couponGraceDays = 3 // working days a payment may be late before it is flagged
	couponEarlyDays = 3 // a payment this many days before the coupon date still belongs to it
	couponMatchDays = 14
	receivedDays    = 60 // how long a received coupon stays in the schedule
)

var (
	wib = time.FixedZone("WIB", 7*60*60)

	couponMonths = map[int]bool{1: true, 3: true, 6: true, 12: true}

	couponNet       = big.NewRat(90, 100) // after the 10% final tax on bond coupons
	couponTolerance = big.NewRat(2, 100)
)

// BondIncome is an Income of an owner; AssetID is 0 while it is not linked to a bond.
type BondIncome struct {
	AssetID       int    `json:"-"`
	OwnerID       int    `json:"-"`
	TransactionID int    `json:"transaction_id"`
	Date          string `json:"date"` // YYYY-MM-DD
	Amount        string `json:"amount"`
}

// CouponDate is one expected coupon of an open bond.
type CouponDate struct {
	AssetID    int         `json:"asset_id"`
	OwnerID    int         `json:"owner_id"`
	Name       string      `json:"name"`
	Date       string      `json:"date"`     // coupon date of the bond
	PayDate    string      `json:"pay_date"` // moved to Monday from a weekend; holidays are not known
	Expected   string      `json:"expected"` // after tax; empty without a rate
	Status     string      `json:"status"`
	Received   string      `json:"received"`   // linked Income, empty when none
	Differs    bool        `json:"differs"`    // received is more than 2% away from expected
	Suggestion *BondIncome `json:"suggestion"` // unlinked Income that looks like this coupon
}

type BondMaturity struct {
	AssetID int    `json:"asset_id"`
	OwnerID int    `json:"owner_id"`
	Name    string `json:"name"`
	Date    string `json:"date"`
	Days    int    `json:"days"` // negative = past
}

// BondMissing is an open bond without the terms needed for its schedule.
type BondMissing struct {
	AssetID int      `json:"asset_id"`
	OwnerID int      `json:"owner_id"`
	Name    string   `json:"name"`
	Fields  []string `json:"fields"`
}

type BondSchedule struct {
	Coupons    []CouponDate   `json:"coupons"`
	Maturities []BondMaturity `json:"maturities"`
	Missing    []BondMissing  `json:"missing"`
}

// today is the current WIB date at midnight UTC, like every parsed date here.
func today() time.Time {
	y, m, d := time.Now().In(wib).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// addMonths keeps the day, or takes the last day of a shorter month.
func addMonths(d time.Time, months int) time.Time {
	first := time.Date(d.Year(), d.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(d.Day(), last)-1)
}

// couponDates lists the coupon dates in [from, to], counted back from maturity.
func couponDates(maturity time.Time, months int, from, to time.Time) []time.Time {
	var dates []time.Time
	for n := 0; ; n += months {
		d := addMonths(maturity, -n)
		if d.Before(from) {
			break
		}
		if !d.After(to) {
			dates = append(dates, d)
		}
	}
	sort.Slice(dates, func(i, j int) bool { return dates[i].Before(dates[j]) })
	return dates
}

// workingDay moves a weekend to the next Monday.
func workingDay(d time.Time) time.Time {
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

func addWorkingDays(d time.Time, n int) time.Time {
	for ; n > 0; n-- {
		d = workingDay(d.AddDate(0, 0, 1))
	}
	return d
}

// expectedCoupon is one coupon after tax; nil without a rate.
func expectedCoupon(a Summary) (*big.Rat, error) {
	if a.CouponRate == "" {
		return nil, nil
	}
	rate, err := money(a.CouponRate)
	if err != nil {
		return nil, err
	}
	faceValue := a.FaceValue
	if faceValue == "" {
		faceValue = a.Cost
	}
	face, err := money(faceValue)
	if err != nil {
		return nil, err
	}
	v := new(big.Rat).Mul(face, rate)
	v.Mul(v, big.NewRat(int64(a.CouponMonths), 1200))
	return v.Mul(v, couponNet), nil
}

func closeTo(amount, expected *big.Rat) bool {
	diff := new(big.Rat).Sub(amount, expected)
	return diff.Abs(diff).Cmp(new(big.Rat).Mul(expected, couponTolerance)) <= 0
}

// BondSchedule lists the tracked coupons up to 12 months ahead and the maturities of open bonds.
func (s *Service) BondSchedule(ctx context.Context, ownerID *int) (BondSchedule, error) {
	res := BondSchedule{Coupons: []CouponDate{}, Maturities: []BondMaturity{}, Missing: []BondMissing{}}
	list, err := s.repo.List(ctx, ownerID)
	if err != nil {
		return res, err
	}
	now := today()
	until := now.AddDate(1, 0, 0)

	type bond struct {
		Summary
		dates []time.Time
	}
	var bonds []bond
	earliest := now
	for _, a := range list {
		if a.Type != TypeBond || a.Closed {
			continue
		}
		missing := BondMissing{AssetID: a.ID, OwnerID: a.OwnerID, Name: a.Name}
		if a.MaturityDate == "" {
			missing.Fields = append(missing.Fields, "maturity")
		}
		if a.CouponMonths == 0 {
			missing.Fields = append(missing.Fields, "coupon frequency")
		}
		if a.CouponRate == "" {
			missing.Fields = append(missing.Fields, "coupon rate")
		}
		if len(missing.Fields) > 0 {
			res.Missing = append(res.Missing, missing)
		}
		if a.MaturityDate == "" {
			continue
		}
		maturity, err := time.Parse(dateLayout, a.MaturityDate)
		if err != nil {
			return res, fmt.Errorf("could not parse maturity of asset %d: %w", a.ID, err)
		}
		res.Maturities = append(res.Maturities, BondMaturity{AssetID: a.ID, OwnerID: a.OwnerID, Name: a.Name,
			Date: a.MaturityDate, Days: int(maturity.Sub(now).Hours() / 24)})
		if a.CouponMonths == 0 {
			continue
		}
		from := now
		if a.CouponFrom != "" {
			if from, err = time.Parse(dateLayout, a.CouponFrom); err != nil {
				return res, fmt.Errorf("could not parse coupon start of asset %d: %w", a.ID, err)
			}
		}
		if from.Before(earliest) {
			earliest = from
		}
		bonds = append(bonds, bond{a, couponDates(maturity, a.CouponMonths, from, until)})
	}
	sort.Slice(res.Maturities, func(i, j int) bool { return res.Maturities[i].Date < res.Maturities[j].Date })
	if len(bonds) == 0 {
		return res, nil
	}

	incomes, err := s.repo.ListBondIncomes(ctx, ownerID, earliest.AddDate(0, 0, -couponEarlyDays).Format(dateLayout))
	if err != nil {
		return res, err
	}
	suggested := map[int]bool{}
	for _, b := range bonds {
		expected, err := expectedCoupon(b.Summary)
		if err != nil {
			return res, err
		}
		for _, d := range b.dates {
			pay := workingDay(d)
			c := CouponDate{AssetID: b.ID, OwnerID: b.OwnerID, Name: b.Name,
				Date: d.Format(dateLayout), PayDate: pay.Format(dateLayout)}
			if expected != nil {
				c.Expected = expected.FloatString(2)
			}

			// An Income belongs to the coupon whose period it falls in.
			first := d.AddDate(0, 0, -couponEarlyDays).Format(dateLayout)
			next := addMonths(d, b.CouponMonths).AddDate(0, 0, -couponEarlyDays).Format(dateLayout)
			if c.Date == b.MaturityDate {
				next = "9999-12-31" // nothing follows the last coupon
			}
			lastMatch := pay.AddDate(0, 0, couponMatchDays).Format(dateLayout)
			received := new(big.Rat)
			for i, in := range incomes {
				if in.Date < first || in.Date >= next {
					continue
				}
				amount, err := money(in.Amount)
				if err != nil {
					return res, err
				}
				if in.AssetID == b.ID {
					received.Add(received, amount)
					c.Status = CouponReceived
				} else if in.AssetID == 0 && in.OwnerID == b.OwnerID && c.Suggestion == nil && expected != nil &&
					!suggested[in.TransactionID] && in.Date <= lastMatch && closeTo(amount, expected) {
					c.Suggestion = &incomes[i]
				}
			}
			switch {
			case c.Status == CouponReceived:
				c.Suggestion = nil
				c.Received = received.FloatString(2)
				c.Differs = expected != nil && !closeTo(received, expected)
				if pay.AddDate(0, 0, receivedDays).Before(now) {
					continue
				}
			case now.Before(pay):
				c.Status = CouponUpcoming
			case now.After(addWorkingDays(pay, couponGraceDays)):
				c.Status = CouponNotReceived
			default:
				c.Status = CouponDue
			}
			if c.Suggestion != nil {
				suggested[c.Suggestion.TransactionID] = true
			}
			res.Coupons = append(res.Coupons, c)
		}
	}
	sort.SliceStable(res.Coupons, func(i, j int) bool { return res.Coupons[i].PayDate < res.Coupons[j].PayDate })
	return res, nil
}

// couponSchedule validates the frequency and the first date to track. An empty frequency clears
// both; a frequency without a date tracks from today.
func couponSchedule(months, from string) (*int, *string, error) {
	start, err := optionalDate(from)
	if err != nil {
		return nil, nil, err
	}
	if months = strings.TrimSpace(months); months == "" {
		return nil, nil, nil
	}
	n, err := strconv.Atoi(months)
	if err != nil || !couponMonths[n] {
		return nil, nil, fmt.Errorf("%w: coupon frequency must be every 1, 3, 6 or 12 months", accounts.ErrInvalidInput)
	}
	if start == nil {
		d := today().Format(dateLayout)
		start = &d
	}
	return &n, start, nil
}

func (h *Handler) BondSchedule(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	ownerID, ok := ownerQuery(w, r)
	if !ok {
		return
	}
	schedule, err := h.service.BondSchedule(ctx, ownerID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, schedule)
}
