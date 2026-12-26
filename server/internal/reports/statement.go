package reports

import "strconv"

type StatementTransaction struct {
	BookingDate      string  `db:"booking_date" json:"bookingDate"`
	CounterpartyName *string `db:"counterparty_name" json:"counterpartyName"`
	Description      *string `db:"description" json:"description"`
	Amount           int64   `db:"amount" json:"amount"`
}

type StatementAccount struct {
	Name            string  `json:"name"`
	InstitutionName *string `json:"institutionName"`
	// IBANMasked is already masked.
	IBANMasked *string `json:"ibanMasked"`
	Currency   string  `json:"currency"`
}

type AccountStatementInput struct {
	Account        StatementAccount `json:"account"`
	From           string           `json:"from"`
	To             string           `json:"to"`
	OpeningBalance int64            `json:"openingBalance"`
	ClosingBalance int64            `json:"closingBalance"`
	// Transactions are oldest first.
	Transactions []StatementTransaction `json:"transactions"`
	// GeneratedOn (YYYY-MM-DD) is also the PDF creation date.
	GeneratedOn string `json:"generatedOn"`
}

func AccountStatementTitle(in AccountStatementInput) string {
	return "Account statement " + in.Account.Name + " " + in.From + " to " + in.To
}

func AccountStatementReport(in AccountStatementInput) []byte {
	cur := in.Account.Currency
	var incoming, outgoing int64
	for _, t := range in.Transactions {
		if t.Amount > 0 {
			incoming += t.Amount
		} else {
			outgoing -= t.Amount
		}
	}
	adjustment := in.ClosingBalance - in.OpeningBalance - (incoming - outgoing)

	currency := "Currency " + cur
	summary := func(label, value string) []cell {
		return []cell{one(para{text: label, color: muted}), one(para{text: value, face: bold}).rightAligned()}
	}
	rows := [][]cell{{header("Date"), header("Counterparty / description"), headerRight("Amount")}}
	for _, t := range in.Transactions {
		var lines []para
		if t.CounterpartyName != nil && *t.CounterpartyName != "" {
			lines = append(lines, para{text: *t.CounterpartyName, face: bold})
		}
		if t.Description != nil && *t.Description != "" {
			lines = append(lines, para{text: *t.Description, color: muted})
		}
		if lines == nil {
			lines = []para{{}}
		}
		value := para{text: Money(t.Amount, cur)}
		if t.Amount < 0 {
			value.color = red
		}
		rows = append(rows, []cell{one(para{text: t.BookingDate, noWrap: true}), stack(lines...), amount(value)})
	}

	return render(AccountStatementTitle(in), in.GeneratedOn, func(l *layout) {
		l.heading(in.Account.Name, details(in.Account.InstitutionName, in.Account.IBANMasked, &currency))
		l.paragraph(para{text: "Statement from " + in.From + " to " + in.To}, 10, 0)
		l.y += 10
		l.table(table{widths: []float64{fill, auto}, plain: true, rows: [][]cell{
			summary("Opening balance", Money(in.OpeningBalance, cur)),
			summary("Total in", Money(incoming, cur)),
			summary("Total out", Money(outgoing, cur)),
			summary("Closing balance", Money(in.ClosingBalance, cur)),
			summary("Payments", strconv.Itoa(len(in.Transactions))),
		}})
		if adjustment != 0 {
			l.paragraph(para{text: "Adjusted by balance snapshot: " + Money(adjustment, cur), face: italic, size: 9}, 6, 0)
		}
		l.section("Payments")
		if len(in.Transactions) == 0 {
			l.paragraph(para{text: "No payments in this period.", face: italic}, 0, 0)
			return
		}
		l.table(listing([]float64{62, fill, auto}, rows...))
	})
}
