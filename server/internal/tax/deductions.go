package tax

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

// DeductionTypes are in the order totals are listed.
var DeductionTypes = []string{"pillar_3a", "donations", "medical", "childcare", "commuting", "education", "debt_interest", "alimony", "other"}

var DeductionLabels = map[string]string{
	"pillar_3a":     "Pillar 3a contributions",
	"donations":     "Donations",
	"medical":       "Medical and health costs",
	"childcare":     "Childcare",
	"commuting":     "Commuting",
	"education":     "Further education",
	"debt_interest": "Debt interest",
	"alimony":       "Alimony",
	"other":         "Other deductions",
}

type MappingInput struct {
	CategoryID string `json:"categoryId"`
	// DeductionType is "" to clear the mapping.
	DeductionType string `json:"deductionType"`
}

func ParseDeductionMapping(p *form.Parser) MappingInput {
	in := MappingInput{CategoryID: form.ID(p, "categoryId")}
	v, ok := p.Raw("deductionType")
	s, isText := v.(string)
	if !ok || !isText || s != "" && !slices.Contains(DeductionTypes, s) {
		p.Fail("deductionType", "Invalid input")
	}
	in.DeductionType = s
	return in
}

type MappingView struct {
	CategoryID string  `json:"categoryId"`
	Name       string  `json:"name"`
	ParentID   *string `json:"parentId"`
	// Own is set on this category itself.
	Own *string `json:"own"`
	// Effective is the own mapping, else the parent's.
	Effective *string `json:"effective"`
	Inherited bool    `json:"inherited"`
}

type DeductionLine struct {
	// Key is unique within a summary: `tx:<id>` for a transaction, `tx:<id>:<part id>`
	// for a part of a split one, `c:<id>` for a manual 3a contribution.
	Key string `json:"key"`
	// TransactionID is nil for a manual pillar 3a contribution.
	TransactionID *string `json:"transactionId"`
	// Source is "category" or "pillar_3a".
	Source string `json:"source"`
	// AccountID is that of the transaction; for a manual 3a contribution the pillar 3a account.
	AccountID string `json:"accountId"`
	Date      string `json:"date"`
	// Label is the counterparty, for display only.
	Label *string `json:"label"`
	// Amount is the deductible amount: positive for money spent, negative for a refund.
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	// CategoryID is nil for pillar 3a lines (they are not category-based).
	CategoryID *string `json:"categoryId"`
	Excluded   bool    `json:"excluded"`
	// ExplicitYear: the year comes from the transaction's deduction-year tag.
	ExplicitYear bool `json:"explicitYear"`
}

type DeductionTotal struct {
	Type     string          `json:"type"`
	Currency string          `json:"currency"`
	Total    int64           `json:"total"`
	Lines    []DeductionLine `json:"lines"`
}

type ExcludedLine struct {
	DeductionLine
	Type string `json:"type"`
}

type DeductionSummary struct {
	Year int `json:"year"`
	// Totals are in fixed type order, then currency; only combinations with counted lines.
	Totals []DeductionTotal `json:"totals"`
	// Excluded lines are left out of the totals, kept visible so they can be put back.
	Excluded []ExcludedLine `json:"excluded"`
}

type category struct {
	ID       string  `db:"id"`
	Name     string  `db:"name"`
	ParentID *string `db:"parent_id"`
}

func ownMappings(ctx context.Context, userID string) (map[string]string, error) {
	type row struct {
		CategoryID string `db:"category_id"`
		Type       string `db:"deduction_type"`
	}
	rows, err := db.All[row](ctx, "SELECT category_id, deduction_type FROM deduction_mappings WHERE user_id = ?", userID)
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.CategoryID] = r.Type
	}
	return out, err
}

func userCategories(ctx context.Context, userID string) ([]category, error) {
	return db.All[category](ctx, "SELECT id, name, parent_id FROM categories WHERE user_id = ? ORDER BY name", userID)
}

func ListDeductionMappings(ctx context.Context, userID string) ([]MappingView, error) {
	cats, err := userCategories(ctx, userID)
	if err != nil {
		return nil, err
	}
	own, err := ownMappings(ctx, userID)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, c := range cats {
		ids[c.ID] = true
	}
	slices.SortStableFunc(cats, func(a, b category) int { return js.Compare(a.Name, b.Name) })
	of := func(id string) *string {
		if t, ok := own[id]; ok {
			return &t
		}
		return nil
	}
	view := func(c category) MappingView {
		v := MappingView{CategoryID: c.ID, Name: c.Name, ParentID: c.ParentID, Own: of(c.ID)}
		v.Effective = v.Own
		if v.Own == nil && c.ParentID != nil {
			v.Effective = of(*c.ParentID)
			v.Inherited = v.Effective != nil
		}
		return v
	}
	out := []MappingView{}
	for _, p := range cats {
		if p.ParentID != nil && ids[*p.ParentID] {
			continue
		}
		out = append(out, view(p))
		for _, c := range cats {
			if c.ParentID != nil && *c.ParentID == p.ID {
				out = append(out, view(c))
			}
		}
	}
	return out, nil
}

// SetCategoryDeduction sets (or, with nil, clears) the deduction type of one of
// the user's categories.
func SetCategoryDeduction(ctx context.Context, userID, categoryID string, deductionType *string) error {
	// The ownership check and the write are one unit, so the category cannot go in between.
	return db.TxLock(ctx, locks.Categories(userID), func(ctx context.Context) error {
		name, err := db.First[string](ctx, "SELECT name FROM categories WHERE user_id = ? AND id = ? LIMIT 1", userID, categoryID)
		if err != nil {
			return err
		}
		if name == nil {
			return errs.NotFound("Category")
		}
		previous, err := db.First[string](ctx, "SELECT deduction_type FROM deduction_mappings WHERE user_id = ? AND category_id = ? LIMIT 1", userID, categoryID)
		if err != nil {
			return err
		}
		if err := audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "deduction_mapping.update", EntityID: categoryID, Summary: name},
			audit.Snapshot{"deductionType": previous}, audit.Snapshot{"deductionType": deductionType}); err != nil {
			return err
		}
		if deductionType == nil {
			_, err = db.Delete(ctx, "deduction_mappings", "user_id = ? AND category_id = ?", userID, categoryID)
			return err
		}
		_, err = db.InsertOn(ctx, "deduction_mappings", db.Values{
			"user_id": userID, "category_id": categoryID, "deduction_type": *deductionType,
			"created_at": clock.Now(), "updated_at": clock.Now(),
		}, "ON CONFLICT (user_id, category_id) DO UPDATE SET deduction_type = excluded.deduction_type, updated_at = excluded.updated_at")
		return err
	})
}

func SetTransactionDeductionExcluded(ctx context.Context, userID, transactionID string, excluded bool) error {
	return transfers.UpdateUnlessMirror(ctx, userID, transactionID, db.Values{"deduction_excluded": excluded}, "left out of the deductions")
}

// SetTransactionDeductionYear deducts a transaction in year instead of its
// booking year, or clears the override with nil.
func SetTransactionDeductionYear(ctx context.Context, userID, transactionID string, year *int64) error {
	return transfers.UpdateUnlessMirror(ctx, userID, transactionID, db.Values{"deduction_year": year}, "deducted in another year")
}

// Deductions are the deductions for one tax year: the user's mapped categories
// (subcategories inherit their parent's mapping unless they have their own)
// summed per type and currency. A transaction counts for its deduction year when
// it has one, otherwise for the year of its booking date. Spending adds, refunds
// reduce; no currency conversion.
//
// The pillar_3a type additionally contains the year's pillar 3a contributions
// (detected payments and manual entries, ordinary and buy-in), counted for the
// year of their credit date. A detected payment is only ever counted as a
// contribution, never as a category-mapped line, so it cannot land in two tax
// years.
func Deductions(ctx context.Context, userID string, year int) (*DeductionSummary, error) {
	own, err := ownMappings(ctx, userID)
	if err != nil {
		return nil, err
	}
	groups := map[string]*DeductionTotal{}
	var order []*DeductionTotal
	excluded := []ExcludedLine{}
	add := func(deductionType string, line DeductionLine) {
		if line.Excluded {
			excluded = append(excluded, ExcludedLine{line, deductionType})
			return
		}
		key := deductionType + "|" + line.Currency
		group := groups[key]
		if group == nil {
			group = &DeductionTotal{Type: deductionType, Currency: line.Currency, Lines: []DeductionLine{}}
			groups[key] = group
			order = append(order, group)
		}
		group.Total += line.Amount
		group.Lines = append(group.Lines, line)
	}

	if len(own) > 0 {
		// A detected 3a payment belongs to its contribution (and credit-date year).
		payments, err := pillar3a.DetectedContributions(ctx, userID)
		if err != nil {
			return nil, err
		}
		detected := map[string]bool{}
		for _, d := range payments {
			detected[d.TransactionID] = true
		}
		cats, err := userCategories(ctx, userID)
		if err != nil {
			return nil, err
		}
		parents := map[string]*string{}
		for _, c := range cats {
			parents[c.ID] = c.ParentID
		}
		typeOf := func(categoryID string) string {
			if t := own[categoryID]; t != "" {
				return t
			}
			if parent := parents[categoryID]; parent != nil {
				return own[*parent]
			}
			return ""
		}

		type row struct {
			ID               string  `db:"id"`
			AccountID        string  `db:"account_id"`
			BookingDate      string  `db:"booking_date"`
			CounterpartyName *string `db:"counterparty_name"`
			Amount           int64   `db:"amount"`
			Currency         string  `db:"currency"`
			CategoryID       *string `db:"category_id"`
			DeductionYear    *int64  `db:"deduction_year"`
			Excluded         bool    `db:"deduction_excluded"`
		}
		const inYear = "t.source <> 'mirror' AND (t.deduction_year = ? OR (t.deduction_year IS NULL AND t.booking_date >= ? AND t.booking_date <= ?))"
		bounds := []any{year, fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-12-31", year)}
		splits, err := ledger.LoadSplits(ctx, userID, inYear, bounds...)
		if err != nil {
			return nil, err
		}
		rows, err := db.All[row](ctx, "SELECT "+db.Cols[row]("t")+" FROM transactions t WHERE t.user_id = ? AND "+inYear+
			" ORDER BY t.booking_date, t.seq, t.id", append([]any{userID}, bounds...)...)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			for _, part := range ledger.CategoryParts(r.Amount, r.CategoryID, splits[r.ID]) {
				if part.CategoryID == nil {
					continue
				}
				deductionType := typeOf(*part.CategoryID)
				if deductionType == "" || deductionType == "pillar_3a" && detected[r.ID] {
					continue
				}
				key := "tx:" + r.ID
				if part.SplitID != nil {
					key += ":" + *part.SplitID
				}
				add(deductionType, DeductionLine{
					Key: key, TransactionID: &r.ID, Source: "category", AccountID: r.AccountID, Date: r.BookingDate,
					Label: r.CounterpartyName, Amount: -part.Amount, Currency: r.Currency, CategoryID: part.CategoryID,
					Excluded: r.Excluded, ExplicitYear: r.DeductionYear != nil,
				})
			}
		}
	}

	contributions, err := pillar3a.ListContributions(ctx, userID, pillar3a.ListOptions{Year: &year})
	if err != nil {
		return nil, err
	}
	if len(contributions) > 0 {
		var ids []string
		for _, c := range contributions {
			if c.TransactionID != nil {
				ids = append(ids, *c.TransactionID)
			}
		}
		flaggedIDs, err := db.All[string](ctx, "SELECT id FROM transactions WHERE user_id = ? AND deduction_excluded = ? AND id IN (?)", userID, true, ids)
		if err != nil {
			return nil, err
		}
		for _, c := range contributions {
			accountID := c.AccountID
			if c.PaidFromAccountID != nil {
				accountID = *c.PaidFromAccountID
			}
			add("pillar_3a", DeductionLine{
				Key: c.Key, TransactionID: c.TransactionID, Source: "pillar_3a", AccountID: accountID, Date: c.Date,
				Label: &c.PortfolioName, Amount: c.Amount, Currency: pillar3a.Currency,
				Excluded: c.TransactionID != nil && slices.Contains(flaggedIDs, *c.TransactionID),
			})
		}
		for _, g := range order {
			if g.Type == "pillar_3a" {
				slices.SortStableFunc(g.Lines, func(a, b DeductionLine) int { return strings.Compare(a.Date, b.Date) })
			}
		}
	}

	totals := []DeductionTotal{}
	for _, g := range order {
		totals = append(totals, *g)
	}
	slices.SortStableFunc(totals, func(a, b DeductionTotal) int {
		return cmp.Or(slices.Index(DeductionTypes, a.Type)-slices.Index(DeductionTypes, b.Type), js.Compare(a.Currency, b.Currency))
	})
	return &DeductionSummary{year, totals, excluded}, nil
}
