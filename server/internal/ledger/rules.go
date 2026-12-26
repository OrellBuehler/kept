package ledger

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

type CategoryRule struct {
	ID                   string  `db:"id" json:"id"`
	CategoryID           string  `db:"category_id" json:"categoryId"`
	Priority             int64   `db:"priority" json:"priority"`
	CounterpartyContains *string `db:"counterparty_contains" json:"counterpartyContains"`
	DescriptionContains  *string `db:"description_contains" json:"descriptionContains"`
	CounterpartyIBAN     *string `db:"counterparty_iban" json:"counterpartyIban"`
	AmountSign           *string `db:"amount_sign" json:"amountSign"`
}

type RuleView struct {
	CategoryRule
	CategoryName string `json:"categoryName"`
}

type RuleInput struct {
	CategoryID           string  `json:"categoryId"`
	Priority             int64   `json:"priority"`
	CounterpartyContains *string `json:"counterpartyContains"`
	DescriptionContains  *string `json:"descriptionContains"`
	CounterpartyIBAN     *string `json:"counterpartyIban"`
	AmountSign           *string `json:"amountSign"`
}

var priorityPattern = regexp.MustCompile(`^\d{1,4}$`)

func ParseRule(p *form.Parser) RuleInput {
	in := RuleInput{
		CategoryID: form.ID(p, "categoryId"),
		Priority: form.Convert(p.Str("priority").Trim().Map(func(v string) string {
			if v == "" {
				return "100"
			}
			return v
		}).Match(priorityPattern, "Enter a priority between 0 and 9999."), func(v string) (int64, string) {
			n, _ := strconv.ParseInt(v, 10, 64)
			return n, ""
		}),
		CounterpartyContains: form.OptionalText(p, "counterpartyContains", 100, "Counterparty text"),
		DescriptionContains:  form.OptionalText(p, "descriptionContains", 100, "Description text"),
		CounterpartyIBAN:     form.OptionalText(p, "counterpartyIban", 34, "IBAN"),
		AmountSign:           p.Opt("amountSign").OneOf(AmountSigns, "Choose income or expense.").Ptr(),
	}
	if p.Refinable() && in.CounterpartyContains == nil && in.DescriptionContains == nil && in.CounterpartyIBAN == nil && in.AmountSign == nil {
		p.Fail("form", "Set at least one condition.")
	}
	return in
}

func (in RuleInput) normalized() RuleInput {
	if in.CounterpartyIBAN != nil {
		v := iban.Normalize(*in.CounterpartyIBAN)
		in.CounterpartyIBAN = &v
	}
	return in
}

func (in RuleInput) values() db.Values {
	return db.Values{"category_id": in.CategoryID, "priority": in.Priority, "counterparty_contains": in.CounterpartyContains,
		"description_contains": in.DescriptionContains, "counterparty_iban": in.CounterpartyIBAN, "amount_sign": in.AmountSign}
}

// RuleFields is a rule in the change log.
func RuleFields(r CategoryRule) audit.Snapshot {
	return audit.Snapshot{"categoryId": r.CategoryID, "priority": r.Priority, "counterpartyContains": r.CounterpartyContains,
		"descriptionContains": r.DescriptionContains, "counterpartyIban": r.CounterpartyIBAN, "amountSign": r.AmountSign}
}

// RuleSubject is what a rule looks at.
type RuleSubject struct {
	Amount           int64   `db:"amount" json:"amount"`
	CounterpartyName *string `db:"counterparty_name" json:"counterpartyName"`
	CounterpartyIBAN *string `db:"counterparty_iban" json:"counterpartyIban"`
	Description      *string `db:"description" json:"description"`
}

func contains(haystack *string, needle string) bool {
	return haystack != nil && strings.Contains(js.Lower(*haystack), js.Lower(needle))
}

// RuleMatches: all set conditions must match; text matching ignores case.
func RuleMatches(r CategoryRule, t RuleSubject) bool {
	switch {
	case r.CounterpartyContains != nil && !contains(t.CounterpartyName, *r.CounterpartyContains),
		r.DescriptionContains != nil && !contains(t.Description, *r.DescriptionContains),
		r.CounterpartyIBAN != nil && (t.CounterpartyIBAN == nil || iban.Normalize(*t.CounterpartyIBAN) != iban.Normalize(*r.CounterpartyIBAN)),
		str(r.AmountSign) == "income" && t.Amount <= 0,
		str(r.AmountSign) == "expense" && t.Amount >= 0:
		return false
	}
	return true
}

// Categorize returns the first matching rule's category. The rules must be in priority order.
func Categorize(rules []CategoryRule, t RuleSubject) *string {
	for _, r := range rules {
		if RuleMatches(r, t) {
			return &r.CategoryID
		}
	}
	return nil
}

var ruleColumns = db.Cols[CategoryRule]("r")

// LoadRules returns the user's rules in the order they are applied.
func LoadRules(ctx context.Context, userID string) ([]CategoryRule, error) {
	return db.All[CategoryRule](ctx, "SELECT "+ruleColumns+" FROM category_rules r WHERE r.user_id = ? ORDER BY r.priority, r.created_at, r.seq, r.id", userID)
}

func ListRules(ctx context.Context, userID string) ([]RuleView, error) {
	categories, err := ListCategories(ctx, userID)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, c := range categories {
		names[c.ID] = c.Name
	}
	rules, err := LoadRules(ctx, userID)
	out := make([]RuleView, len(rules))
	for i, r := range rules {
		out[i] = RuleView{r, names[r.CategoryID]}
	}
	return out, err
}

func getRule(ctx context.Context, userID, id string) (*CategoryRule, error) {
	row, err := db.First[CategoryRule](ctx, "SELECT "+ruleColumns+" FROM category_rules r WHERE r.user_id = ? AND r.id = ? LIMIT 1", userID, id)
	if err == nil && row == nil {
		err = errs.NotFound("Rule")
	}
	return row, err
}

// categoryName is the rule's label in the change log: the category it files into.
func categoryName(ctx context.Context, userID, categoryID string) (*string, error) {
	return db.First[string](ctx, "SELECT name FROM categories WHERE user_id = ? AND id = ? LIMIT 1", userID, categoryID)
}

func assertCategory(ctx context.Context, userID, categoryID string) error {
	found, err := findCategory(ctx, userID, categoryID)
	if err == nil && found == nil {
		err = errs.ForField(errs.Invalid, "Choose a category.", "categoryId")
	}
	return err
}

func CreateRule(ctx context.Context, userID string, in RuleInput) (*CategoryRule, error) {
	return db.TxValue(ctx, locks.Categories(userID), func(ctx context.Context) (*CategoryRule, error) {
		if err := assertCategory(ctx, userID, in.CategoryID); err != nil {
			return nil, err
		}
		v := in.normalized().values()
		v["user_id"] = userID
		created, err := db.InsertRow[CategoryRule](ctx, "category_rules", v)
		if err != nil {
			return nil, err
		}
		name, err := categoryName(ctx, userID, created.CategoryID)
		if err != nil {
			return nil, err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "category_rule.create", EntityID: created.ID, Summary: name, After: RuleFields(*created)})
		return created, err
	})
}

// UpdateRuleInTx validates and applies a rule update inside a transaction you
// hold. An edit and the revert of one each write their own change log entry.
func UpdateRuleInTx(ctx context.Context, userID, id string, in RuleInput) (before, after CategoryRule, err error) {
	row, err := getRule(ctx, userID, id)
	if err != nil {
		return before, after, err
	}
	if err := assertCategory(ctx, userID, in.CategoryID); err != nil {
		return before, after, err
	}
	in = in.normalized()
	_, err = db.Update(ctx, "category_rules", in.values(), "user_id = ? AND id = ?", userID, id)
	return *row, CategoryRule{id, in.CategoryID, in.Priority, in.CounterpartyContains, in.DescriptionContains, in.CounterpartyIBAN, in.AmountSign}, err
}

func UpdateRule(ctx context.Context, userID, id string, in RuleInput) (*CategoryRule, error) {
	err := db.TxLock(ctx, locks.Categories(userID), func(ctx context.Context) error {
		before, after, err := UpdateRuleInTx(ctx, userID, id, in)
		if err != nil {
			return err
		}
		name, err := categoryName(ctx, userID, after.CategoryID)
		if err != nil {
			return err
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "category_rule.update", EntityID: id, Summary: name}, RuleFields(before), RuleFields(after))
	})
	if err != nil {
		return nil, err
	}
	return getRule(ctx, userID, id)
}

func DeleteRule(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Categories(userID), func(ctx context.Context) error {
		r, err := db.First[model.CategoryRule](ctx, "SELECT * FROM category_rules WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
		if err != nil {
			return err
		}
		if r == nil {
			return errs.NotFound("Rule")
		}
		if _, err := db.Delete(ctx, "category_rules", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		name, err := categoryName(ctx, userID, r.CategoryID)
		if err != nil {
			return err
		}
		before := RuleFields(CategoryRule{r.ID, r.CategoryID, r.Priority, r.CounterpartyContains, r.DescriptionContains, r.CounterpartyIBAN, r.AmountSign})
		before["seq"], before["createdAt"] = r.Seq, int64(r.CreatedAt)
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "category_rule.delete", EntityID: id, Summary: name, Before: before})
		return err
	})
}

type ApplyResult struct {
	Scanned     int `json:"scanned"`
	Categorized int `json:"categorized"`
}

type subject struct {
	ID        string  `db:"id"`
	AccountID string  `db:"account_id"`
	Currency  string  `db:"currency"`
	Reference *string `db:"reference"`
	Source    string  `db:"source"`
	RuleSubject
}

// uncategorizedRows is what rules may file: mirrors (counter-transactions made from a transfer) never are.
func uncategorizedRows(ctx context.Context, userID string) ([]subject, error) {
	return db.All[subject](ctx, "SELECT "+db.Cols[subject]("t")+" FROM transactions t WHERE t.user_id = ? AND t.category_id IS NULL AND t.source <> 'mirror'", userID)
}

// fileRows files rows as the rules say and records it as one change. Rows that
// got a category meanwhile are left alone. It returns how many were filed.
func fileRows(ctx context.Context, userID string, rules []CategoryRule, rows []subject) (int, error) {
	n := 0
	// Which transactions went into which category, for the change log.
	byCategory := map[string][]string{}
	for _, r := range rows {
		c := Categorize(rules, r.RuleSubject)
		if c == nil {
			continue
		}
		updated, err := db.Update(ctx, "transactions", db.Values{"category_id": *c}, "user_id = ? AND id = ? AND category_id IS NULL", userID, r.ID)
		if err != nil {
			return 0, err
		}
		if updated > 0 {
			byCategory[*c] = append(byCategory[*c], r.ID)
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	after := audit.Snapshot{"categorized": n, "byCategory": byCategory}
	if n > audit.MaxRevertibleIDs {
		// Past the cap only the count is kept and the entry cannot be reverted.
		after = audit.Snapshot{"categorized": n, "tooLarge": true}
	}
	summary := "Categorized " + plural(n, "transaction")
	_, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: "category_rule.apply", EntityID: "*", Summary: &summary, After: after})
	return n, err
}

// ApplyRulesToUncategorized runs the user's rules over transactions that have
// no category; a category set before, by hand or by a rule, always wins.
func ApplyRulesToUncategorized(ctx context.Context, userID string) (ApplyResult, error) {
	rules, err := LoadRules(ctx, userID)
	if err != nil {
		return ApplyResult{}, err
	}
	rows, err := uncategorizedRows(ctx, userID)
	if err != nil || len(rules) == 0 {
		return ApplyResult{Scanned: len(rows)}, err
	}
	n, err := db.TxValue(ctx, "", func(ctx context.Context) (int, error) { return fileRows(ctx, userID, rules, rows) })
	return ApplyResult{len(rows), n}, err
}
