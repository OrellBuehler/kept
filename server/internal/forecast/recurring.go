package forecast

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
	"github.com/OrellBuehler/kept/server/internal/recurring"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

const RecurringSource = "recurring"

// Amounts this close are taken to be the same payment.
const amountTolerance = 0.1

// How long after the usual payment date a bill for it may be due.
const billTermDays = 30

// side is one expected movement on one account.
type side struct {
	occurrence recurring.ProjectedOccurrence
	account    *Account
	date       string
	amount     int64
	// otherID is the user's account on the other end, when the money only moves; "" otherwise.
	otherID string
	// counter: the receiving or paying end derived from the series' own side.
	counter bool
}

type otherEnd struct {
	accountID string
	// amount and currency are those booked on that account for the last payment; nil when not known.
	amount   *int64
	currency string
}

func aboutSame(a, b int64) bool {
	return (a > 0) == (b > 0) && (a < 0) == (b < 0) && float64(max(a-b, b-a)) <= float64(max(a, -a))*amountTolerance
}

func (s *side) near(date string) bool {
	d := dates.Between(s.date, date)
	return max(d, -d) <= recurring.CadenceTolerance(s.occurrence.Cadence)
}

func (s *side) paidTo() string {
	if s.occurrence.CounterpartyIBAN == nil {
		return ""
	}
	return *s.occurrence.CounterpartyIBAN
}

// without drops the sides something else covers; one thing covers one side only.
// With several ways to match, the first one gets its pick of all sides.
func without[T any](sides []*side, covers []T, ways ...func(s *side, cover T) bool) []*side {
	used := make([]bool, len(covers))
	open := sides
	for _, matches := range ways {
		kept := make([]*side, 0, len(open))
	next:
		for _, s := range open {
			for i, c := range covers {
				if !used[i] && matches(s, c) {
					used[i] = true
					continue next
				}
			}
			kept = append(kept, s)
		}
		open = kept
	}
	return open
}

// otherEnds finds where the money of each series' last payment went to, or came
// from, when that is an account of the user: the linked transfer, else the other
// IBAN, else the pillar 3a deposit reference. By series id.
func otherEnds(ctx context.Context, userID string, series []recurring.ProjectedOccurrence, ibans map[string]string) (map[string]otherEnd, error) {
	ids := make([]string, len(series))
	for i, s := range series {
		ids[i] = s.Latest.TransactionID
	}
	type link struct {
		Out    *string `db:"out_transaction_id"`
		Into   *string `db:"in_transaction_id"`
		Status string  `db:"status"`
		From   string  `db:"from_account_id"`
		To     string  `db:"to_account_id"`
	}
	links, err := db.All[link](ctx, `SELECT out_transaction_id, in_transaction_id, status, from_account_id, to_account_id FROM transfers
		WHERE user_id = ? AND (out_transaction_id IN (?) OR in_transaction_id IN (?))`, userID, ids, ids)
	if err != nil {
		return nil, err
	}
	type deposit struct {
		Reference string `db:"deposit_reference"`
		AccountID string `db:"account_id"`
	}
	deposits, err := db.All[deposit](ctx, "SELECT deposit_reference, account_id FROM portfolios WHERE user_id = ? AND deposit_reference IS NOT NULL", userID)
	if err != nil {
		return nil, err
	}
	linkOf := map[string]link{}
	counterpartIDs := []string{}
	for _, l := range links {
		for _, id := range []*string{l.Out, l.Into} {
			if id != nil {
				linkOf[*id] = l
				counterpartIDs = append(counterpartIDs, *id)
			}
		}
	}
	type row struct {
		ID       string `db:"id"`
		Amount   int64  `db:"amount"`
		Currency string `db:"currency"`
	}
	rows, err := db.All[row](ctx, "SELECT id, amount, currency FROM transactions WHERE user_id = ? AND id IN (?)", userID, counterpartIDs)
	if err != nil {
		return nil, err
	}
	booked := map[string]row{}
	for _, r := range rows {
		booked[r.ID] = r
	}
	references := map[string]string{}
	referenceSet := jsonx.Set{}
	for _, d := range deposits {
		references[d.Reference] = d.AccountID
		referenceSet.Add(d.Reference)
	}

	out := map[string]otherEnd{}
	for _, s := range series {
		latest := s.Latest
		var end otherEnd
		if l, ok := linkOf[latest.TransactionID]; ok {
			if l.Status == "dismissed" {
				continue
			}
			other := l.Out
			end.accountID = l.From
			if l.Out != nil && *l.Out == latest.TransactionID {
				other, end.accountID = l.Into, l.To
			}
			if other != nil {
				if r, ok := booked[*other]; ok {
					end.amount, end.currency = &r.Amount, r.Currency
				}
			}
		} else {
			if s.CounterpartyIBAN != nil && *s.CounterpartyIBAN != "" {
				end.accountID = ibans[iban.Normalize(*s.CounterpartyIBAN)]
			}
			if end.accountID == "" && pillar3a.IsContributionPayment(referenceSet,
				pillar3a.Payment{Amount: s.Amount, Currency: s.Currency, Reference: latest.Reference}) {
				end.accountID = references[pillar3a.MatchReference(*latest.Reference)]
			}
		}
		if end.accountID != "" && end.accountID != latest.AccountID {
			out[s.SeriesID] = end
		}
	}
	return out, nil
}

// unprojectedAccounts is the accounts in use that the forecast does not project:
// property and long-term debts.
func unprojectedAccounts(ctx context.Context, userID string, series []recurring.ProjectedOccurrence, projected map[string]*Account) (jsonx.Set, error) {
	missing := []string{}
	for _, s := range series {
		if projected[s.Latest.AccountID] == nil {
			missing = append(missing, s.Latest.AccountID)
		}
	}
	out := jsonx.Set{}
	if len(missing) == 0 {
		return out, nil
	}
	type row struct {
		ID   string `db:"id"`
		Type string `db:"type"`
	}
	rows, err := db.All[row](ctx, "SELECT id, type FROM accounts WHERE user_id = ? AND archived = ? AND id IN (?)", userID, false, missing)
	for _, r := range rows {
		if !dashboard.IsSpendingAccount(r.Type) {
			out.Add(r.ID)
		}
	}
	return out, err
}

// toSides is both ends of every expected occurrence. A side on an account the
// forecast does not project (archived, a loan, or of another currency) is left out.
func toSides(occurrences []recurring.ProjectedOccurrence, accounts map[string]*Account, unprojected jsonx.Set, others map[string]otherEnd) []*side {
	out := []*side{}
	for _, o := range occurrences {
		ownID := o.Latest.AccountID
		account := accounts[ownID]
		if account != nil && account.Currency != o.Currency || account == nil && !unprojected.Has(ownID) {
			continue
		}
		end, linked := others[o.SeriesID]
		if account != nil {
			out = append(out, &side{occurrence: o, account: account, date: o.Date, amount: o.Amount, otherID: end.accountID})
		}
		other := accounts[end.accountID]
		if !linked || other == nil {
			continue
		}
		var amount int64
		switch {
		case other.Currency == o.Currency:
			amount = -o.Amount
		case end.currency == other.Currency && end.amount != nil:
			amount = *end.amount
		default:
			continue
		}
		out = append(out, &side{occurrence: o, account: other, date: o.Date, amount: amount, otherID: ownID, counter: true})
	}
	return out
}

// withoutDoubledEnds: when both ends of a standing order are detected (money
// out here, money in there), each series already is the other one's counterpart.
func withoutDoubledEnds(sides []*side) []*side {
	counters, own := []*side{}, []*side{}
	for _, s := range sides {
		if s.counter {
			counters = append(counters, s)
		} else {
			own = append(own, s)
		}
	}
	kept := without(counters, own, func(s, o *side) bool {
		return o.account.ID == s.account.ID && aboutSame(s.amount, o.amount) && s.near(o.date) &&
			(o.otherID == s.otherID || o.otherID == "" && o.occurrence.CounterpartyIBAN == nil)
	})
	return slices.DeleteFunc(sides, func(s *side) bool { return s.counter && !slices.Contains(kept, s) })
}

// withoutBookedEnds drops counter sides whose money the account already shows as booked.
func withoutBookedEnds(ctx context.Context, userID string, sides []*side, ibans map[string]string) ([]*side, error) {
	counters := []*side{}
	margin, first, last := 0, "", ""
	accountIDs := jsonx.Set{}
	for _, s := range sides {
		if !s.counter {
			continue
		}
		counters = append(counters, s)
		accountIDs.Add(s.account.ID)
		margin = max(margin, recurring.CadenceTolerance(s.occurrence.Cadence))
		if first == "" || s.date < first {
			first = s.date
		}
		last = max(last, s.date)
	}
	if len(counters) == 0 {
		return sides, nil
	}
	type booking struct {
		AccountID        string  `db:"account_id"`
		Date             string  `db:"booking_date"`
		Amount           int64   `db:"amount"`
		CounterpartyIBAN *string `db:"counterparty_iban"`
	}
	booked, err := db.All[booking](ctx, `SELECT account_id, booking_date, amount, counterparty_iban FROM transactions
		WHERE user_id = ? AND account_id IN (?) AND booking_date >= ? AND booking_date <= ? ORDER BY booking_date, id`,
		userID, accountIDs.Sorted(), dates.AddDays(first, -margin), dates.AddDays(last, margin))
	if err != nil {
		return nil, err
	}
	open := without(counters, booked, func(s *side, t booking) bool {
		return t.AccountID == s.account.ID && aboutSame(s.amount, t.Amount) && s.near(t.Date) &&
			(t.CounterpartyIBAN == nil || ibans[iban.Normalize(*t.CounterpartyIBAN)] == s.otherID)
	})
	return slices.DeleteFunc(sides, func(s *side) bool { return s.counter && !slices.Contains(open, s) }), nil
}

func nameKey(name *string) string {
	if key := recurring.CounterpartyKey(recurring.DetectInput{CounterpartyName: name}); key != nil {
		return *key
	}
	return ""
}

// withoutBilled drops payments an open bill of the same payee already stands for.
func withoutBilled(sides []*side, views []bills.WithStatus, ibans map[string]string) []*side {
	open := []bills.WithStatus{}
	for _, b := range views {
		if isPayable(b) && b.DueDate != nil && b.Remaining != nil && *b.Remaining > 0 {
			open = append(open, b)
		}
	}
	samePayee := func(s *side, bill bills.WithStatus) bool {
		if s.amount >= 0 || bill.Currency != s.account.Currency {
			return false
		}
		creditorIBAN := ""
		if bill.CreditorIBAN != nil {
			creditorIBAN = iban.Normalize(*bill.CreditorIBAN)
		}
		// A derived paying side pays the account the series was detected on.
		if s.counter {
			return creditorIBAN != "" && ibans[creditorIBAN] == s.otherID
		}
		if creditorIBAN != "" && s.occurrence.CounterpartyIBAN != nil && creditorIBAN == iban.Normalize(s.paidTo()) {
			return true
		}
		creditor := nameKey(bill.CreditorName)
		return creditor != "" && (creditor == nameKey(&s.occurrence.Name) || creditor == nameKey(s.occurrence.Latest.CounterpartyName))
	}
	return without(sides, open,
		func(s *side, bill bills.WithStatus) bool { return s.near(*bill.DueDate) && samePayee(s, bill) },
		// Paid out of habit weeks before it is due: only for about the usual amount.
		func(s *side, bill bills.WithStatus) bool {
			term := dates.Between(s.date, *bill.DueDate)
			return term > 0 && term <= billTermDays && aboutSame(s.amount, -*bill.Remaining) && samePayee(s, bill)
		})
}

// recurringItems is the items for the confirmed recurring series: the usual
// amount on the account of the latest payment, and for transfers between own
// accounts on the other end too. Left out is what an open bill (views) or a
// planned item (planned, those still expected) already covers.
func recurringItems(ctx context.Context, userID, from, to string, accounts []Account, planned []ProjectedItem, views []bills.WithStatus) ([]ProjectedItem, error) {
	byID := map[string]*Account{}
	for i := range accounts {
		byID[accounts[i].ID] = &accounts[i]
	}
	// Occurrences before from that were never booked may still be on their way.
	all, err := recurring.ProjectRecurring(ctx, userID, "1900-01-01", to)
	if err != nil {
		return nil, err
	}
	occurrences := slices.DeleteFunc(all, func(o recurring.ProjectedOccurrence) bool {
		if o.Latest == nil {
			return true
		}
		// Two payments in a row that did not happen end a series.
		a := byID[o.Latest.AccountID]
		return a != nil && a.TransactionsUntil != nil &&
			*a.TransactionsUntil >= dates.AddDays(recurring.OccurrenceAfter(o.LastDate, o.Cadence, 2), recurring.CadenceTolerance(o.Cadence))
	})
	if len(occurrences) == 0 {
		return nil, nil
	}

	ibans, err := transfers.OwnIBANs(ctx, userID)
	if err != nil {
		return nil, err
	}
	series := []recurring.ProjectedOccurrence{}
	seen := jsonx.Set{}
	for _, o := range occurrences {
		if !seen.Has(o.SeriesID) {
			seen.Add(o.SeriesID)
			series = append(series, o)
		}
	}
	others, err := otherEnds(ctx, userID, series, ibans)
	if err != nil {
		return nil, err
	}
	unprojected, err := unprojectedAccounts(ctx, userID, series, byID)
	if err != nil {
		return nil, err
	}
	sides := withoutDoubledEnds(toSides(occurrences, byID, unprojected, others))
	// A passed date stays expected only while the account's data is not past it,
	// and on the other end only while it can still be booked on the series' own.
	sides = slices.DeleteFunc(sides, func(s *side) bool {
		if s.date >= from {
			return false
		}
		passed := dates.AddDays(s.date, recurring.CadenceTolerance(s.occurrence.Cadence))
		open := func(until *string) bool { return until == nil || *until < passed }
		if !open(s.account.DataUntil) {
			return true
		}
		own := byID[s.occurrence.Latest.AccountID]
		return s.counter && own != nil && !open(own.TransactionsUntil)
	})
	if sides, err = withoutBookedEnds(ctx, userID, sides, ibans); err != nil {
		return nil, err
	}
	sides = without(sides, AssignAccounts(planned, accounts), func(s *side, item ProjectedItem) bool {
		return item.AccountID != nil && *item.AccountID == s.account.ID && aboutSame(s.amount, item.Amount) && s.near(item.Date)
	})
	sides = withoutBilled(sides, views, ibans)

	out := make([]ProjectedItem, len(sides))
	for i, s := range sides {
		// The series is named after the other end, which here is this very account.
		label := s.occurrence.Name
		if s.counter {
			label = "To your own account"
			if s.amount > 0 {
				label = "From your own account"
			}
		}
		out[i] = ProjectedItem{Date: s.date, Amount: s.amount, Currency: s.account.Currency, AccountID: &s.account.ID,
			Source: RecurringSource, Label: label, Ref: &s.occurrence.SeriesID}
	}
	return out, nil
}
