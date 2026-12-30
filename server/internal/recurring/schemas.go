package recurring

import (
	"regexp"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/ledger"
)

type SeriesEditInput struct {
	Name    string `json:"name"`
	Cadence string `json:"cadence"`
	// Amount is positive text; the series keeps its direction (payment or income).
	Amount string `json:"amount"`
	// CancelBy is kept when the form does not send it, as the apps up to 0.10.0 do.
	CancelBy ledger.Patch `json:"cancelBy"`
}

func ParseSeriesEdit(p *form.Parser) SeriesEditInput {
	return SeriesEditInput{
		Name:     p.Str("name").Trim().Min(1, "Name is required.").Max(100, "Name must be at most 100 characters.").Get(),
		Cadence:  p.Str("cadence").OneOf(Cadences, "Choose how often it repeats.").Get(),
		Amount:   p.Str("amount").Get(),
		CancelBy: ledger.Patch{Set: p.Has("cancelBy"), Value: form.OptionalDate(p, "cancelBy")},
	}
}

var leadingSign = regexp.MustCompile(`^[+-]`)

// ParseEditedAmount reads the edited amount in the series' currency: positive
// and not zero. The second result is the problem.
func ParseEditedAmount(text, currency string) (int64, string) {
	v, problem := form.ParseMoney(leadingSign.ReplaceAllString(text, ""), currency)
	if problem == "" && v == 0 {
		problem = "Amount must not be zero."
	}
	return v, problem
}
