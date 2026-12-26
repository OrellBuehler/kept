package ledger

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

// Shorter names would be found inside unrelated ones.
const minPayeeLength = 3

// fold is a payee name as it is compared: rules ignore case, and spaces around it say nothing.
func fold(name *string) string { return js.Lower(js.Trim(str(name))) }

// catchesOtherPayees: whether a rule for needle would also catch a payee other
// than payee: rules match by "contains", so "Ann" takes "Susanne" with it, on
// later imports too.
func catchesOtherPayees(ctx context.Context, userID string, payee *string, needle string) (bool, error) {
	names, err := db.All[*string](ctx, "SELECT DISTINCT counterparty_name FROM transactions WHERE user_id = ? AND source <> 'mirror'", userID)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(names, func(name *string) bool {
		folded := fold(name)
		return folded != fold(payee) && contains(&folded, js.Trim(needle))
	}), nil
}

func findPayment(ctx context.Context, userID, transactionID string) (*subject, error) {
	return db.First[subject](ctx, "SELECT "+db.Cols[subject]("t")+" FROM transactions t WHERE t.user_id = ? AND t.id = ? LIMIT 1", userID, transactionID)
}

// payeeRule is the rule that files this payee's payments of the same direction;
// nil when the payment has no name to go by.
func payeeRule(categoryID string, payment subject) *RuleInput {
	payee := js.Trim(js.Head(js.Trim(str(payment.CounterpartyName)), 100))
	if js.Len(payee) < minPayeeLength {
		return nil
	}
	in := &RuleInput{CategoryID: categoryID, Priority: 100, CounterpartyContains: &payee}
	if payment.Amount != 0 {
		sign := "income"
		if payment.Amount < 0 {
			sign = "expense"
		}
		in.AmountSign = &sign
	}
	return in
}

func (s subject) transferRow() transfers.TransferRow {
	return transfers.TransferRow{ID: s.ID, AccountID: s.AccountID, Amount: s.Amount, Currency: s.Currency,
		Reference: s.Reference, CounterpartyIBAN: s.CounterpartyIBAN, Source: s.Source}
}

type RuleOffer struct {
	CategoryID string `json:"categoryId"`
	Payee      string `json:"payee"`
}

// OfferPayeeRule is what to offer after the user picked a category for a
// payment; nil when a rule would not help or would file too much: no payee, a
// rule covers it already, it only moves money between the user's own accounts,
// or another payee's name contains this one.
func OfferPayeeRule(ctx context.Context, userID, transactionID string, categoryID *string) (*RuleOffer, error) {
	if categoryID == nil {
		return nil, nil
	}
	payment, err := findPayment(ctx, userID, transactionID)
	if err != nil || payment == nil || payment.Source == "mirror" {
		return nil, err
	}
	rule := payeeRule(*categoryID, *payment)
	if rule == nil {
		return nil, nil
	}
	rules, err := LoadRules(ctx, userID)
	if err != nil || Categorize(rules, payment.RuleSubject) != nil {
		return nil, err
	}
	exclusion, err := transfers.LoadTransferExclusion(ctx, userID)
	if err != nil || exclusion.IsTransfer(payment.transferRow()) {
		return nil, err
	}
	payee := *rule.CounterpartyContains
	others, err := catchesOtherPayees(ctx, userID, payment.CounterpartyName, payee)
	if err != nil || others {
		return nil, err
	}
	return &RuleOffer{CategoryID: *categoryID, Payee: payee}, nil
}

type PayeeRuleResult struct {
	RuleID      string `json:"ruleId"`
	Categorized int    `json:"categorized"`
}

// CreatePayeeRule creates the rule OfferPayeeRule offered and files the payments
// to exactly this payee that have no category and are no transfer between own
// accounts. Both show up in the change log and can be undone.
func CreatePayeeRule(ctx context.Context, userID, transactionID, categoryID string) (*PayeeRuleResult, error) {
	payment, err := findPayment(ctx, userID, transactionID)
	if err != nil {
		return nil, err
	}
	if payment == nil {
		return nil, errs.NotFound("Transaction")
	}
	var input *RuleInput
	if payment.Source != "mirror" {
		input = payeeRule(categoryID, *payment)
	}
	if input == nil {
		return nil, errs.New(errs.Invalid, "This payment has no payee to make a rule for.")
	}
	others, err := catchesOtherPayees(ctx, userID, payment.CounterpartyName, *input.CounterpartyContains)
	if err != nil {
		return nil, err
	}
	if others {
		return nil, errs.New(errs.Conflict, "A rule for this name would also file other payees.")
	}
	exclusion, err := transfers.LoadTransferExclusion(ctx, userID)
	if err != nil {
		return nil, err
	}
	rows, err := uncategorizedRows(ctx, userID)
	if err != nil {
		return nil, err
	}
	payee := fold(payment.CounterpartyName)
	rows = slices.DeleteFunc(rows, func(r subject) bool {
		return fold(r.CounterpartyName) != payee || exclusion.IsTransfer(r.transferRow())
	})
	return db.TxValue(ctx, locks.Categories(userID), func(ctx context.Context) (*PayeeRuleResult, error) {
		rules, err := LoadRules(ctx, userID)
		if err != nil {
			return nil, err
		}
		if Categorize(rules, payment.RuleSubject) != nil {
			return nil, errs.New(errs.Conflict, "A rule already covers this payee.")
		}
		rule, err := CreateRule(ctx, userID, *input)
		if err != nil {
			return nil, err
		}
		if rules, err = LoadRules(ctx, userID); err != nil {
			return nil, err
		}
		matching := slices.DeleteFunc(rows, func(r subject) bool { return !RuleMatches(*rule, r.RuleSubject) })
		n, err := fileRows(ctx, userID, rules, matching)
		if err != nil {
			return nil, err
		}
		return &PayeeRuleResult{RuleID: rule.ID, Categorized: n}, nil
	})
}
