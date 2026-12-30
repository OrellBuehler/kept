package health

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/tax"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

type PersonView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	BirthYear *int64 `json:"birthYear"`
	Child     bool   `json:"child"`
	Franchise Meter  `json:"franchise"`
	CoPayment Meter  `json:"coPayment"`
	// Costs are all bills of the year. Own is what stays with the person, Refunded what came back and Open what is
	// still to come, both without what the insurer paid directly.
	Costs    int64 `json:"costs"`
	Own      int64 `json:"own"`
	Refunded int64 `json:"refunded"`
	Open     int64 `json:"open"`
	// HasCosts, of any year: then the person cannot be deleted.
	HasCosts bool `json:"hasCosts"`
}

type CostView struct {
	ID                  string  `json:"id"`
	PersonID            string  `json:"personId"`
	BillID              *string `json:"billId"`
	TreatmentDate       string  `json:"treatmentDate"`
	Provider            string  `json:"provider"`
	Amount              int64   `json:"amount"`
	Coverage            string  `json:"coverage"`
	Payer               string  `json:"payer"`
	SubmittedOn         *string `json:"submittedOn"`
	RefundTransactionID *string `json:"refundTransactionId"`
	Refunded            bool    `json:"refunded"`
	Note                *string `json:"note"`
	Share
	Status string `json:"status"`
}

// BillOption is a bill that is not a health cost yet.
type BillOption struct {
	ID       string  `json:"id"`
	Name     *string `json:"name"`
	Amount   *int64  `json:"amount"`
	Currency string  `json:"currency"`
	Date     *string `json:"date"`
	// Likely: from someone who treated the user before, or paid under a category of health costs.
	Likely bool `json:"likely"`
}

// PaymentOption is money that came in and could be a refund.
type PaymentOption struct {
	ID     string  `json:"id"`
	Date   string  `json:"date"`
	Name   *string `json:"name"`
	Amount int64   `json:"amount"`
	// Left is what the refunds already linked to it do not explain.
	Left int64 `json:"left"`
	// Likely: from someone who paid a refund before.
	Likely bool `json:"likely"`
}

type OpenYear struct {
	Year  int64 `json:"year"`
	Count int   `json:"count"`
}

type Overview struct {
	Year     int64           `json:"year"`
	Years    []int64         `json:"years"`
	People   []PersonView    `json:"people"`
	Costs    []CostView      `json:"costs"`
	Bills    []BillOption    `json:"bills"`
	Payments []PaymentOption `json:"payments"`
	// Open are the other years with something still to do.
	Open []OpenYear `json:"open"`
}

func yearOf(date string) int64 { n, _ := strconv.ParseInt(date[:4], 10, 64); return n }

func isOpen(status string) bool {
	return slices.Contains([]string{"to_submit", "submitted", "refund_due", "at_insurer"}, status)
}

// Load is everything the health costs page shows of a year. billID is a bill
// to offer in any case, "" for none.
func Load(ctx context.Context, userID string, year, currentYear int64, billID string) (Overview, error) {
	out := Overview{Year: year, Years: []int64{}, People: []PersonView{}, Costs: []CostView{}, Open: []OpenYear{}}
	persons, err := people(ctx, userID, "")
	if err != nil {
		return out, err
	}
	costs, err := db.All[model.HealthCost](ctx, "SELECT "+db.Cols[model.HealthCost]("")+" FROM health_costs WHERE user_id = ? ORDER BY treatment_date DESC, created_at DESC, id", userID)
	if err != nil {
		return out, err
	}
	type group struct {
		personID string
		year     int64
	}
	groups := map[group][]model.HealthCost{}
	years := map[int64]bool{currentYear: true, year: true}
	for _, c := range costs {
		k := group{c.PersonID, yearOf(c.TreatmentDate)}
		groups[k] = append(groups[k], c)
		years[k.year] = true
	}
	for y := range years {
		out.Years = append(out.Years, y)
	}
	slices.SortFunc(out.Years, func(a, b int64) int { return cmp.Compare(b, a) })

	refunds := map[string]int64{}
	open := map[int64]int{}
	for _, p := range persons {
		view := PersonView{ID: p.ID, Name: p.Name, BirthYear: p.BirthYear, Child: isChild(p.BirthYear, year)}
		for _, y := range out.Years {
			mine := groups[group{p.ID, y}]
			var franchise int64
			if f := franchiseIn(p.Franchises, y); f != nil {
				franchise = f.Amount
			}
			split, f, c := shares(mine, franchise, coPaymentLimit(isChild(p.BirthYear, y)))
			if y == year {
				view.Franchise, view.CoPayment = f, c
			}
			view.HasCosts = view.HasCosts || len(mine) > 0
			for _, cost := range mine {
				s := split[cost.ID]
				state := status(cost, s)
				if cost.RefundTransactionID != nil {
					refunds[*cost.RefundTransactionID] += deref(s.Refund)
				}
				if y != year {
					if isOpen(state) {
						open[y]++
					}
					continue
				}
				view.Costs += cost.Amount
				view.Own += s.FranchisePart + s.CoPayment + s.NotCovered
				switch {
				case state == "refunded":
					view.Refunded += deref(s.Refund)
				case isOpen(state) && cost.Payer == "me":
					view.Open += deref(s.Refund)
				}
				out.Costs = append(out.Costs, CostView{ID: cost.ID, PersonID: cost.PersonID, BillID: cost.BillID, TreatmentDate: cost.TreatmentDate,
					Provider: cost.Provider, Amount: cost.Amount, Coverage: cost.Coverage, Payer: cost.Payer, SubmittedOn: cost.SubmittedOn,
					RefundTransactionID: cost.RefundTransactionID, Refunded: cost.Refunded, Note: cost.Note, Share: s, Status: state})
			}
		}
		out.People = append(out.People, view)
	}
	// Each person's costs are newest first; so is the list of all.
	slices.SortStableFunc(out.Costs, func(a, b CostView) int { return cmp.Compare(b.TreatmentDate, a.TreatmentDate) })
	for _, y := range out.Years {
		if open[y] > 0 {
			out.Open = append(out.Open, OpenYear{y, open[y]})
		}
	}
	if out.Bills, err = billOptions(ctx, userID, year, billID); err != nil {
		return out, err
	}
	out.Payments, err = paymentOptions(ctx, userID, year, refunds)
	return out, err
}

func lowered(s *string) string {
	if s == nil {
		return ""
	}
	return js.Lower(js.Trim(*s))
}

// billOptions are the invoices of the year and the next one, in which many of
// them arrive, that are not a health cost yet; likely ones first.
func billOptions(ctx context.Context, userID string, year int64, billID string) ([]BillOption, error) {
	type row struct {
		ID            string  `db:"id"`
		CreditorName  *string `db:"creditor_name"`
		CreditorIBAN  *string `db:"creditor_iban"`
		InvoiceNumber *string `db:"invoice_number"`
		Amount        *int64  `db:"amount"`
		Currency      string  `db:"currency"`
		Date          *string `db:"date"`
	}
	rows, err := db.All[row](ctx, `SELECT b.id, b.creditor_name, b.creditor_iban, b.invoice_number, b.amount, b.currency, coalesce(b.issue_date, b.due_date) AS date
		FROM bills b WHERE b.user_id = ? AND b.kind = 'invoice' AND b.cancelled = ?
		AND NOT EXISTS (SELECT 1 FROM health_costs h WHERE h.user_id = b.user_id AND h.bill_id = b.id)
		AND (coalesce(b.issue_date, b.due_date) IS NULL OR coalesce(b.issue_date, b.due_date) BETWEEN ? AND ? OR b.id = ?)`,
		userID, false, fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-12-31", year+1), billID)
	if err != nil || len(rows) == 0 {
		return []BillOption{}, err
	}

	known, err := db.All[struct {
		Provider string  `db:"provider"`
		IBAN     *string `db:"creditor_iban"`
	}](ctx, "SELECT DISTINCT h.provider, b.creditor_iban FROM health_costs h LEFT JOIN bills b ON b.id = h.bill_id WHERE h.user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	providers := map[string]bool{}
	for _, k := range known {
		providers[lowered(&k.Provider)] = true
		if k.IBAN != nil {
			providers[*k.IBAN] = true
		}
	}
	mappings, err := tax.ListDeductionMappings(ctx, userID)
	if err != nil {
		return nil, err
	}
	medical := []string{}
	for _, m := range mappings {
		if m.Effective != nil && *m.Effective == "medical" {
			medical = append(medical, m.CategoryID)
		}
	}
	filed := map[string]bool{}
	if len(medical) > 0 {
		ids, err := db.All[string](ctx, "SELECT DISTINCT ba.bill_id FROM bill_allocations ba JOIN transactions t ON t.id = ba.transaction_id WHERE ba.user_id = ? AND t.category_id IN (?)", userID, medical)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			filed[id] = true
		}
	}

	out := make([]BillOption, len(rows))
	for i, r := range rows {
		name := r.CreditorName
		if name == nil {
			name = r.InvoiceNumber
		}
		likely := filed[r.ID] || r.CreditorIBAN != nil && providers[*r.CreditorIBAN] || r.CreditorName != nil && providers[lowered(r.CreditorName)]
		out[i] = BillOption{r.ID, name, r.Amount, r.Currency, r.Date, likely}
	}
	slices.SortFunc(out, func(a, b BillOption) int {
		date := func(o BillOption) string {
			if o.Date == nil {
				return "9999"
			}
			return *o.Date
		}
		return cmp.Or(likelyFirst(a.Likely, b.Likely), cmp.Compare(date(b), date(a)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func likelyFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// paymentOptions are the payments in CHF that came in since the start of the
// year, own transfers left out, and the ones already linked. refunds is what
// the costs linked to a payment explain of it.
func paymentOptions(ctx context.Context, userID string, year int64, refunds map[string]int64) ([]PaymentOption, error) {
	type row struct {
		ID     string  `db:"id"`
		Date   string  `db:"booking_date"`
		Name   *string `db:"counterparty_name"`
		IBAN   *string `db:"counterparty_iban"`
		Amount int64   `db:"amount"`
		Linked bool    `db:"linked"`
	}
	rows, err := db.All[row](ctx, `SELECT t.id, t.booking_date, t.counterparty_name, t.counterparty_iban, t.amount,
		EXISTS (SELECT 1 FROM health_costs h WHERE h.user_id = t.user_id AND h.refund_transaction_id = t.id) AS linked
		FROM transactions t WHERE t.user_id = ? AND t.currency = ? AND t.amount > 0 AND t.source <> 'mirror'
		AND (t.booking_date BETWEEN ? AND ? AND `+transfers.NotInLinkedTransfer("t")+`
			OR EXISTS (SELECT 1 FROM health_costs h WHERE h.user_id = t.user_id AND h.refund_transaction_id = t.id))
		ORDER BY t.booking_date DESC, t.seq DESC, t.id`,
		userID, Currency, fmt.Sprintf("%04d-01-01", year), fmt.Sprintf("%04d-12-31", year+2))
	if err != nil {
		return nil, err
	}
	senders := map[string]bool{}
	for _, r := range rows {
		if !r.Linked {
			continue
		}
		if r.IBAN != nil {
			senders[*r.IBAN] = true
		}
		if name := lowered(r.Name); name != "" {
			senders[name] = true
		}
	}
	out := make([]PaymentOption, len(rows))
	for i, r := range rows {
		likely := r.IBAN != nil && senders[*r.IBAN] || r.Name != nil && senders[lowered(r.Name)]
		out[i] = PaymentOption{r.ID, r.Date, r.Name, r.Amount, r.Amount - refunds[r.ID], likely}
	}
	slices.SortStableFunc(out, func(a, b PaymentOption) int { return likelyFirst(a.Likely, b.Likely) })
	return out, nil
}
