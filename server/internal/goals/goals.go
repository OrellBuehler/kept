// Package goals is the savings goals: which accounts can hold one, and how far
// each goal is.
package goals

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/balances"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
)

type View struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	AccountID       string  `json:"accountId"`
	AccountName     string  `json:"accountName"`
	AccountArchived bool    `json:"accountArchived"`
	Currency        string  `json:"currency"`
	Target          int64   `json:"target"`
	TargetDate      *string `json:"targetDate"`
	Progress
}

// Account is an account a goal can be put on.
type Account struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	// Value is the balance including holdings, at 100%.
	Value int64 `json:"value"`
	// Free is what no goal claims yet.
	Free int64 `json:"free"`
	// Joint: owned with someone else, the goal still counts the whole balance.
	Joint bool `json:"joint"`
}

type Overview struct {
	// Goals: open and overdue first, reached last; each by target date, then age.
	Goals    []View    `json:"goals"`
	Accounts []Account `json:"accounts"`
}

// GoalsOverview is everything the goals page shows; today "" means the local date.
func GoalsOverview(ctx context.Context, userID, today string) (Overview, error) {
	today = cmp.Or(today, clock.Today())
	out := Overview{Goals: []View{}, Accounts: []Account{}}
	accounts, err := db.All[model.Account](ctx, "SELECT "+db.Cols[model.Account]("a")+" FROM accounts a WHERE a.user_id = ? ORDER BY a.sort_order, a.name, a.id", userID)
	if err != nil {
		return out, err
	}
	rows, err := db.All[model.SavingsGoal](ctx, "SELECT "+db.Cols[model.SavingsGoal]("g")+" FROM savings_goals g WHERE g.user_id = ? ORDER BY g.seq, g.id", userID)
	if err != nil {
		return out, err
	}
	valued := make([]balances.Account, len(accounts))
	byID := map[string]model.Account{}
	for i, a := range accounts {
		valued[i] = balances.Account{ID: a.ID, OpeningBalance: a.OpeningBalance, OpeningDate: a.OpeningDate, TradesMoveCash: a.TradesMoveCash}
		byID[a.ID] = a
	}
	values, err := balances.CurrentTotals(ctx, userID, valued, today)
	if err != nil {
		return out, err
	}
	list := make([]Goal, len(rows))
	for i, g := range rows {
		list[i] = Goal{g.ID, g.AccountID, g.Target, g.TargetDate, g.Seq}
	}
	progress := GoalProgress(list, values, today)
	reached := func(id string) int {
		if progress[id].Status == "reached" {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(list, func(a, b Goal) int { return cmp.Or(reached(a.ID)-reached(b.ID), CompareGoals(a, b)) })
	names := map[string]string{}
	for _, g := range rows {
		names[g.ID] = g.Name
	}
	claimed := map[string]int64{}
	for _, g := range list {
		account, ok := byID[g.AccountID]
		// Deleted between the two reads: the goal is gone with it.
		if !ok {
			continue
		}
		out.Goals = append(out.Goals, View{g.ID, names[g.ID], g.AccountID, account.Name, account.Archived, account.Currency, g.Target, g.TargetDate, progress[g.ID]})
		claimed[g.AccountID] += progress[g.ID].Saved
	}
	for _, a := range accounts {
		if a.Archived || !IsGoalAccountType(a.Type) {
			continue
		}
		value := values[a.ID]
		out.Accounts = append(out.Accounts, Account{a.ID, a.Name, a.Currency, value, max(0, value) - claimed[a.ID], a.ShareBps < 10_000})
	}
	return out, nil
}

func ListGoals(ctx context.Context, userID, today string) ([]View, error) {
	o, err := GoalsOverview(ctx, userID, today)
	return o.Goals, err
}

func AccountHasGoals(ctx context.Context, userID, accountID string) (bool, error) {
	id, err := db.First[string](ctx, "SELECT id FROM savings_goals WHERE user_id = ? AND account_id = ? LIMIT 1", userID, accountID)
	return id != nil, err
}

// Input is the goal form. The target stays text: its decimals depend on the
// account's currency.
type Input struct {
	Name       string  `json:"name"`
	AccountID  string  `json:"accountId"`
	Target     string  `json:"target"`
	TargetDate *string `json:"targetDate"`
}

func Parse(p *form.Parser) Input {
	return Input{
		Name:       p.Str("name").Trim().Min(1, "Name is required.").Max(100, "Name must be at most 100 characters.").Get(),
		AccountID:  form.ID(p, "accountId"),
		Target:     p.Str("target").Trim().Min(1, "Enter an amount.").Get(),
		TargetDate: form.OptionalDate(p, "targetDate"),
	}
}

type goalAccount struct {
	Type     string `db:"type"`
	Currency string `db:"currency"`
	Archived bool   `db:"archived"`
}

func findAccount(ctx context.Context, userID, id string) (*goalAccount, error) {
	a, err := db.First[goalAccount](ctx, "SELECT type, currency, archived FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
	if err == nil && a == nil {
		err = errs.ForField(errs.Invalid, "Choose an account.", "accountId")
	}
	return a, err
}

func (a goalAccount) assertEligible() error {
	if a.Archived {
		return errs.ForField(errs.Invalid, "This account is archived.", "accountId")
	}
	if !IsGoalAccountType(a.Type) {
		return errs.ForField(errs.Invalid, "Choose an account that holds money.", "accountId")
	}
	return nil
}

func parseTarget(value, currency string) (int64, error) {
	v, problem := form.ParseMoney(value, currency)
	if problem == "" && v <= 0 {
		problem = "Amount must be more than zero."
	}
	if problem != "" {
		return 0, errs.ForField(errs.Invalid, problem, "target")
	}
	return v, nil
}

func assertNotPast(date *string, today string) error {
	if date != nil && *date < today {
		return errs.ForField(errs.Invalid, "The date is in the past.", "targetDate")
	}
	return nil
}

// AssertGoalRoom refuses one goal more than a user can have.
func AssertGoalRoom(ctx context.Context, userID string) error {
	n, err := db.Value[int64](ctx, "SELECT count(*) FROM savings_goals WHERE user_id = ?", userID)
	if err == nil && n >= MaxGoals {
		err = errs.New(errs.Conflict, fmt.Sprintf("You can have at most %d savings goals.", MaxGoals))
	}
	return err
}

// State is a goal in the change log. currency is the account's: it says what
// the target is in.
func State(g model.SavingsGoal, currency string) audit.Snapshot {
	return audit.Snapshot{"accountId": g.AccountID, "name": g.Name, "currency": currency, "target": g.Target, "targetDate": g.TargetDate}
}

// CreateGoal returns the new goal's id; today "" means the local date.
func CreateGoal(ctx context.Context, userID string, in Input, today string) (string, error) {
	today = cmp.Or(today, clock.Today())
	return db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (string, error) {
		account, err := findAccount(ctx, userID, in.AccountID)
		if err != nil {
			return "", err
		}
		if err := account.assertEligible(); err != nil {
			return "", err
		}
		target, err := parseTarget(in.Target, account.Currency)
		if err != nil {
			return "", err
		}
		if err := assertNotPast(in.TargetDate, today); err != nil {
			return "", err
		}
		if err := AssertGoalRoom(ctx, userID); err != nil {
			return "", err
		}
		created, err := db.InsertRow[model.SavingsGoal](ctx, "savings_goals", db.Values{
			"user_id": userID, "account_id": in.AccountID, "name": in.Name, "target": target, "target_date": in.TargetDate,
		})
		if err != nil {
			return "", err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "savings_goal.create", EntityID: created.ID, Summary: &created.Name, After: State(*created, account.Currency)})
		return created.ID, err
	})
}

// Found is a goal with its account's currency.
type Found struct {
	model.SavingsGoal
	Currency string `db:"currency"`
}

func foundQuery() string {
	return "SELECT " + db.Cols[model.SavingsGoal]("g") + ", a.currency FROM savings_goals g JOIN accounts a ON a.id = g.account_id"
}

// FindGoal is nil when the user has no such goal.
func FindGoal(ctx context.Context, userID, id string) (*Found, error) {
	return db.First[Found](ctx, foundQuery()+" WHERE g.user_id = ? AND a.user_id = ? AND g.id = ? LIMIT 1", userID, userID, id)
}

func existing(ctx context.Context, userID, id string) (*Found, error) {
	g, err := FindGoal(ctx, userID, id)
	if err == nil && g == nil {
		err = errs.NotFound("Savings goal")
	}
	return g, err
}

func UpdateGoal(ctx context.Context, userID, id string, in Input, today string) error {
	today = cmp.Or(today, clock.Today())
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		current, err := existing(ctx, userID, id)
		if err != nil {
			return err
		}
		account, err := findAccount(ctx, userID, in.AccountID)
		if err != nil {
			return err
		}
		// A goal whose account was archived since can still be edited where it is.
		if in.AccountID != current.AccountID {
			if err := account.assertEligible(); err != nil {
				return err
			}
		}
		target, err := parseTarget(in.Target, account.Currency)
		if err != nil {
			return err
		}
		if in.TargetDate == nil || current.TargetDate == nil || *in.TargetDate != *current.TargetDate {
			if err := assertNotPast(in.TargetDate, today); err != nil {
				return err
			}
		}
		updated, err := db.UpdateRows[model.SavingsGoal](ctx, "savings_goals", db.Values{
			"account_id": in.AccountID, "name": in.Name, "target": target, "target_date": in.TargetDate,
		}, "user_id = ? AND id = ?", userID, id)
		if err != nil {
			return err
		}
		if len(updated) == 0 {
			return errs.ChangedMeanwhile()
		}
		return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "savings_goal.update", EntityID: id, Summary: &updated[0].Name},
			State(current.SavingsGoal, current.Currency), State(updated[0], account.Currency), "currency")
	})
}

func deleteGoalInTx(ctx context.Context, userID string, g Found) error {
	if _, err := db.Delete(ctx, "savings_goals", "user_id = ? AND id = ?", userID, g.ID); err != nil {
		return err
	}
	before := State(g.SavingsGoal, g.Currency)
	before["seq"], before["createdAt"] = g.Seq, g.CreatedAt.Ms()
	_, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: "savings_goal.delete", EntityID: g.ID, Summary: &g.Name, Before: before})
	return err
}

func DeleteGoal(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		current, err := existing(ctx, userID, id)
		if err != nil {
			return err
		}
		return deleteGoalInTx(ctx, userID, *current)
	})
}

// DeleteGoalsOfAccountInTx records what the foreign key would remove without a
// trace in the change log.
func DeleteGoalsOfAccountInTx(ctx context.Context, userID, accountID string) error {
	rows, err := db.All[Found](ctx, foundQuery()+" WHERE g.user_id = ? AND g.account_id = ? ORDER BY g.seq, g.id", userID, accountID)
	if err != nil {
		return err
	}
	for _, g := range rows {
		if err := deleteGoalInTx(ctx, userID, g); err != nil {
			return err
		}
	}
	return nil
}
