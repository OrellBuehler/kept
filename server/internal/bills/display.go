package bills

// TransactionDisplay is what the bill screens show of a payment. Amount is
// signed from the account holder's view: outgoing is negative.
type TransactionDisplay struct {
	ID               string  `db:"id" json:"id"`
	AccountID        string  `db:"account_id" json:"accountId"`
	AccountName      string  `db:"account_name" json:"accountName"`
	BookingDate      string  `db:"booking_date" json:"bookingDate"`
	Amount           int64   `db:"amount" json:"amount"`
	Currency         string  `db:"currency" json:"currency"`
	CounterpartyName *string `db:"counterparty_name" json:"counterpartyName"`
	Description      *string `db:"description" json:"description"`
	Reference        *string `db:"reference" json:"reference"`
}

// transactionDisplayColumns selects a TransactionDisplay from transactions t joined with accounts a.
const transactionDisplayColumns = "t.id, t.account_id, a.name AS account_name, t.booking_date, t.amount, t.currency, t.counterparty_name, t.description, t.reference"
