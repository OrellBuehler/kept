package goals

import (
	"cmp"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/js"
)

const MaxGoals = 50

// IsGoalAccountType reports whether a goal can be put on such an account: it has
// to hold money, so no property, debts or credit cards.
func IsGoalAccountType(t string) bool {
	return !slices.Contains([]string{"credit_card", "property", "mortgage", "loan"}, t)
}

type Goal struct {
	ID         string  `db:"id" json:"id"`
	AccountID  string  `db:"account_id" json:"accountId"`
	Target     int64   `db:"target" json:"target"`
	TargetDate *string `db:"target_date" json:"targetDate"`
	Seq        int64   `db:"seq" json:"seq"`
}

type Progress struct {
	Saved     int64 `json:"saved"`
	Remaining int64 `json:"remaining"`
	// Percent is whole and rounded down: 100 only when reached.
	Percent int64  `json:"percent"`
	Status  string `json:"status"`
	// MonthsLeft is nil without a date, and when reached or overdue.
	MonthsLeft *int64 `json:"monthsLeft"`
	// Monthly is what to put aside each month to be on time; nil like MonthsLeft.
	Monthly *int64 `json:"monthly"`
}

// CompareGoals orders by target date (none last), then the order they were added.
func CompareGoals(a, b Goal) int {
	switch {
	case a.TargetDate == nil && b.TargetDate != nil:
		return 1
	case a.TargetDate != nil && b.TargetDate == nil:
		return -1
	case a.TargetDate != nil && *a.TargetDate != *b.TargetDate:
		return strings.Compare(*a.TargetDate, *b.TargetDate)
	}
	return cmp.Or(cmp.Compare(a.Seq, b.Seq), js.Compare(a.ID, b.ID))
}

// MonthsUntil is the whole months from today until date, at least 1. A month's
// last day completes a month.
func MonthsUntil(today, date string) int64 {
	parts := func(s string) (y, m, d int) {
		p := strings.SplitN(s, "-", 3)
		for len(p) < 3 {
			p = append(p, "")
		}
		y, _ = strconv.Atoi(p[0])
		m, _ = strconv.Atoi(p[1])
		d, _ = strconv.Atoi(p[2])
		return
	}
	y1, m1, d1 := parts(today)
	y2, m2, d2 := parts(date)
	monthEnd := time.Date(y2, time.Month(m2)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	months := (y2-y1)*12 + m2 - m1
	if d2 < d1 && d2 < monthEnd {
		months--
	}
	return int64(max(months, 1))
}

// GoalProgress shares each account's balance among its goals: they are filled in
// the order of CompareGoals, each up to its target, so nothing is counted twice.
func GoalProgress(list []Goal, balances map[string]int64, today string) map[string]Progress {
	sorted := slices.Clone(list)
	slices.SortStableFunc(sorted, CompareGoals)
	left := map[string]int64{}
	out := make(map[string]Progress, len(list))
	for _, g := range sorted {
		available, ok := left[g.AccountID]
		if !ok {
			available = max(0, balances[g.AccountID])
		}
		saved := min(g.Target, available)
		left[g.AccountID] = available - saved
		p := Progress{Saved: saved, Remaining: g.Target - saved, Status: "open"}
		p.Percent = new(big.Int).Quo(new(big.Int).Mul(big.NewInt(saved), big.NewInt(100)), big.NewInt(g.Target)).Int64()
		switch {
		case p.Remaining == 0:
			p.Status = "reached"
		case g.TargetDate != nil && *g.TargetDate < today:
			p.Status = "overdue"
		case g.TargetDate != nil:
			months := MonthsUntil(today, *g.TargetDate)
			monthly := (p.Remaining + months - 1) / months
			p.MonthsLeft, p.Monthly = &months, &monthly
		}
		out[g.ID] = p
	}
	return out
}
