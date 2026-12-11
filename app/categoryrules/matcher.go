package categoryrules

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"unicode"
)

type Rule struct {
	CategoryID           int
	Category             string // category name, resolved by JOIN
	Field, Type, Pattern string
	Priority             int
}

// Keys holds the values a parser can supply; empty means "not available".
type Keys struct {
	Description string
	MerchantPAN string
	DestAccount string
}

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

// Normalize uppercases and collapses everything except letters and digits to single spaces.
func Normalize(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToUpper(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteRune(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

func compact(s string) string { return strings.ReplaceAll(Normalize(s), " ", "") }

func (r *Repository) LoadActive(ctx context.Context) ([]Rule, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT c.id, c.name, cr.match_field, cr.match_type, cr.pattern, cr.priority
		FROM category_rules cr JOIN categories c ON c.id = cr.category_id
		WHERE cr.active`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rules []Rule
	for rows.Next() {
		var r Rule
		if err := rows.Scan(&r.CategoryID, &r.Category, &r.Field, &r.Type, &r.Pattern, &r.Priority); err != nil {
			return nil, err
		}
		if r.Field == "description" {
			r.Pattern = Normalize(r.Pattern)
		} else {
			r.Pattern = compact(r.Pattern)
		}
		rules = append(rules, r)
	}
	return rules, rows.Err()
}

// Match returns the category name of the best rule, or ok=false when nothing matches.
// Order: merchant_pan, then dest_account, then description; within a field,
// higher priority first, then longer pattern.
func Match(rules []Rule, k Keys) (string, bool) {
	for _, field := range []string{"merchant_pan", "dest_account", "description"} {
		var value string
		switch field {
		case "merchant_pan":
			value = compact(k.MerchantPAN)
		case "dest_account":
			value = compact(k.DestAccount)
		default:
			value = Normalize(k.Description)
		}
		if value == "" {
			continue
		}
		var hits []Rule
		for _, r := range rules {
			if r.Field != field || r.Pattern == "" {
				continue
			}
			if (r.Type == "exact" && value == r.Pattern) ||
				(r.Type == "contains" && strings.Contains(value, r.Pattern)) {
				hits = append(hits, r)
			}
		}
		if len(hits) > 0 {
			sort.SliceStable(hits, func(i, j int) bool {
				if hits[i].Priority != hits[j].Priority {
					return hits[i].Priority > hits[j].Priority
				}
				return len(hits[i].Pattern) > len(hits[j].Pattern)
			})
			return hits[0].Category, true
		}
	}
	return "", false
}
