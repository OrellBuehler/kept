// Package importers turns the bytes of a bank file (camt.053, camt.054, MT940,
// CSV, XLSX) into normalized statements. It is pure: no database, no files.
//
// The external ids are stored and decide whether a booking was imported before:
// what goes into them must never change.
package importers

// NormalizedTransaction is one booking as read from a file.
type NormalizedTransaction struct {
	ExternalID string `json:"externalId"`
	// Ids earlier importer versions derived for the same booking; matched as duplicates.
	LegacyExternalIDs []string `json:"legacyExternalIds,omitempty"`
	BookingDate       string   `json:"bookingDate"`
	ValueDate         *string  `json:"valueDate"`
	Amount            int64    `json:"amount"`
	Currency          string   `json:"currency"`
	OriginalAmount    *int64   `json:"originalAmount"`
	OriginalCurrency  *string  `json:"originalCurrency"`
	CounterpartyName  *string  `json:"counterpartyName"`
	CounterpartyIban  *string  `json:"counterpartyIban"`
	Description       *string  `json:"description"`
	Reference         *string  `json:"reference"`
	ReferenceType     *string  `json:"referenceType"`
	Reversal          bool     `json:"reversal"`
}

type NormalizedBalance struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Date     string `json:"date"`
}

type NormalizedStatement struct {
	AccountIban    *string                 `json:"accountIban"`
	AccountOtherID *string                 `json:"accountOtherId"`
	Currency       string                  `json:"currency"`
	StatementID    *string                 `json:"statementId"`
	FromDate       *string                 `json:"fromDate"`
	ToDate         *string                 `json:"toDate"`
	OpeningBalance *NormalizedBalance      `json:"openingBalance"`
	ClosingBalance *NormalizedBalance      `json:"closingBalance"`
	Transactions   []NormalizedTransaction `json:"transactions"`
}

type RowError struct {
	RowNumber int    `json:"rowNumber"`
	Message   string `json:"message"`
}

// FormatError says why a file, or a mapping applied to it, cannot be read.
// RowErrors (the first ten) and TotalErrors are set when data rows are invalid.
type FormatError struct {
	Message     string
	RowErrors   []RowError
	TotalErrors int
}

func (e *FormatError) Error() string { return e.Message }

// fail aborts the parse; the exported functions turn it into their error.
func fail(message string) { panic(&FormatError{Message: message}) }

func catch(err *error) {
	switch p := recover().(type) {
	case nil:
	case *FormatError:
		*err = p
	default:
		panic(p)
	}
}

// opt is null for an empty string.
func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
