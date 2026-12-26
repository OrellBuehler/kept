package review

import (
	"cmp"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/js"
)

type SankeyItem struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Color *string `json:"color"`
	// Amount is in positive minor units.
	Amount        int64 `json:"amount"`
	Uncategorized bool  `json:"uncategorized"`
}

type SankeyNode struct {
	ID    string  `json:"id"`
	Label string  `json:"label"`
	Value int64   `json:"value"`
	Color *string `json:"color"`
	// Kind is income, expense, other, uncategorized, saved, deficit or total.
	Kind string `json:"kind"`
	// Column 0 holds the sources, 1 the total, 2 the destinations.
	Column int `json:"column"`
}

type SankeyGraph struct {
	Left  []SankeyNode `json:"left"`
	Total *SankeyNode  `json:"total"`
	Right []SankeyNode `json:"right"`
}

type SankeyOptions struct {
	MaxIncome  *int `json:"maxIncome"`
	MaxExpense *int `json:"maxExpense"`
}

func sankeySide(items []SankeyItem, limit int, kind string, column int) []SankeyNode {
	var named []SankeyItem
	var uncategorized int64
	for _, i := range items {
		switch {
		case i.Amount <= 0:
		case i.Uncategorized:
			uncategorized += i.Amount
		default:
			named = append(named, i)
		}
	}
	slices.SortStableFunc(named, func(a, b SankeyItem) int {
		return cmp.Or(cmp.Compare(b.Amount, a.Amount), js.Compare(a.Label, b.Label))
	})
	shown, rest := named, []SankeyItem(nil)
	// A single category left over is shown rather than grouped.
	if len(named) > limit+1 {
		shown, rest = named[:limit], named[limit:]
	}
	nodes := []SankeyNode{}
	for _, i := range shown {
		nodes = append(nodes, SankeyNode{kind + ":" + i.Key, i.Label, i.Amount, i.Color, kind, column})
	}
	if len(rest) > 0 {
		var other int64
		for _, i := range rest {
			other += i.Amount
		}
		nodes = append(nodes, SankeyNode{kind + ":other", "Other", other, nil, "other", column})
	}
	if uncategorized > 0 {
		nodes = append(nodes, SankeyNode{kind + ":uncategorized", "Uncategorized", uncategorized, nil, "uncategorized", column})
	}
	return nodes
}

// BuildSankeyGraph lays out income categories, the total and expense
// categories. The biggest named categories per side are kept (5 and 8 unless
// given), the rest is grouped as "Other"; uncategorized amounts always get their
// own node. Surplus becomes a "Saved" node on the right, a shortfall a "From
// savings" node on the left, so both sides add up.
func BuildSankeyGraph(income, expenses []SankeyItem, opts SankeyOptions) SankeyGraph {
	maxIncome, maxExpense := 5, 8
	if opts.MaxIncome != nil {
		maxIncome = *opts.MaxIncome
	}
	if opts.MaxExpense != nil {
		maxExpense = *opts.MaxExpense
	}
	left := sankeySide(income, maxIncome, "income", 0)
	right := sankeySide(expenses, maxExpense, "expense", 2)
	var in, out int64
	for _, n := range left {
		in += n.Value
	}
	for _, n := range right {
		out += n.Value
	}
	if in > out {
		right = append(right, SankeyNode{"saved", "Saved", in - out, nil, "saved", 2})
	} else if out > in {
		left = append(left, SankeyNode{"deficit", "From savings", out - in, nil, "deficit", 0})
	}
	total := max(in, out)
	if total == 0 {
		return SankeyGraph{Left: []SankeyNode{}, Right: []SankeyNode{}}
	}
	return SankeyGraph{left, &SankeyNode{"total", "Total", total, nil, "total", 1}, right}
}
