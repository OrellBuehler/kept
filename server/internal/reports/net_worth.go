package reports

import (
	"strings"

	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/money"
)

// NetWorthBalance is an account's balance with its IBAN masked.
type NetWorthBalance struct {
	dashboard.AccountBalance
	// NoIBAN keeps the IBAN of the balance out.
	NoIBAN     *string `json:"iban,omitempty"`
	IBANMasked *string `json:"ibanMasked"`
}

type NetWorthReportInput struct {
	// Series is the history per currency; all have the same dates.
	Series   []dashboard.NetWorthCurrencySeries `json:"series"`
	Balances []NetWorthBalance                  `json:"balances"`
	// AsOf (YYYY-MM-DD) is also the PDF creation date.
	AsOf string `json:"asOf"`
	// Basis "share" prints every account at its ownership share; the series
	// must have been built the same way. "" is "total".
	Basis string `json:"basis"`
}

func NetWorthReportTitle(in NetWorthReportInput) string {
	if in.Basis == money.BasisShare {
		return "Net worth, my share " + in.AsOf
	}
	return "Net worth " + in.AsOf
}

func NetWorthReport(in NetWorthReportInput) []byte {
	share := in.Basis == money.BasisShare
	currencies := jsonx.Set{}
	for _, b := range in.Balances {
		currencies.Add(b.Currency)
	}
	return render(NetWorthReportTitle(in), in.AsOf, func(l *layout) {
		if share {
			l.heading("Net worth, my share", "Balances as of "+in.AsOf+", each account counted at your ownership share")
		} else {
			l.heading("Net worth", "Balances as of "+in.AsOf)
		}
		if len(currencies) == 0 {
			l.paragraph(para{text: "No accounts.", face: italic}, 16, 0)
		}

		for _, currency := range currencies.Sorted() {
			widths := []float64{fill, 80, auto}
			head := []cell{header("Account"), header("Type"), headerRight("Balance")}
			if share {
				widths = []float64{fill, 80, 50, auto}
				head = []cell{header("Account"), header("Type"), headerRight("Share"), headerRight("Balance (share)")}
			}
			rows := [][]cell{head}
			var total int64
			for _, a := range in.Balances {
				if a.Currency != currency {
					continue
				}
				value := a.Balance
				if share {
					value = a.ShareBalance
				}
				total += value
				var institution *string
				if a.Institution != nil {
					institution = &a.Institution.Name
				}
				row := []cell{
					stack(para{text: a.Name, face: bold}, para{text: details(institution, a.IBANMasked), color: muted}),
					one(para{text: strings.ReplaceAll(a.Type, "_", " ")}),
				}
				if share {
					row = append(row, one(para{text: money.FormatShare(a.ShareBps)}).rightAligned())
				}
				rows = append(rows, append(row, amount(para{text: Money(value, currency)})))
			}
			last := []cell{one(para{text: "Total", face: bold}), one(para{})}
			if share {
				last = append(last, one(para{}))
			}
			rows = append(rows, append(last, amount(para{text: Money(total, currency), face: bold})))
			l.section("Accounts in " + currency)
			l.table(listing(widths, rows...))
		}

		if len(in.Series) == 0 || len(in.Series[0].Points) == 0 {
			return
		}
		widths, head := []float64{fill}, []cell{header("Date")}
		for _, s := range in.Series {
			widths, head = append(widths, auto), append(head, headerRight(s.Currency))
		}
		rows := [][]cell{head}
		for i, point := range in.Series[0].Points {
			row := []cell{one(para{text: point.Date})}
			for _, s := range in.Series {
				row = append(row, amount(para{text: Money(s.Points[i].Amount, s.Currency)}))
			}
			rows = append(rows, row)
		}
		if share {
			l.section("History (my share)")
		} else {
			l.section("History")
		}
		l.table(listing(widths, rows...))
	})
}
