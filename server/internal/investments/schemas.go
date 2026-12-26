package investments

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/quantity"
)

var SecurityKinds = []string{"etf", "stock", "fund", "bond", "other"}

var (
	isinShape     = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{9}[0-9]$`)
	symbolPattern = regexp.MustCompile(`^[A-Z0-9.^=_-]{1,24}$`)
	digitsPattern = regexp.MustCompile(`^\d+$`)
)

// IsValidISIN is the Luhn check over the ISIN with letters expanded to 10..35.
func IsValidISIN(isin string) bool {
	if !isinShape.MatchString(isin) {
		return false
	}
	var digits strings.Builder
	for _, c := range isin {
		if c >= '0' && c <= '9' {
			digits.WriteRune(c)
		} else {
			digits.WriteString(strconv.Itoa(int(c - 55)))
		}
	}
	d := digits.String()
	sum, double := 0, false
	for i := len(d) - 1; i >= 0; i-- {
		n := int(d[i] - '0')
		if double {
			if n *= 2; n > 9 {
				n -= 9
			}
		}
		sum += n
		double = !double
	}
	return sum%10 == 0
}

func positive(label string) func(string) (int64, string) {
	return func(v string) (int64, string) {
		n, err := quantity.Parse(v)
		switch {
		case err != nil:
			return 0, "Enter a valid " + strings.ToLower(label) + " with at most 8 decimals, e.g. 12.5."
		case n <= 0:
			return 0, label + " must be greater than zero."
		}
		return n, ""
	}
}

type SecurityInput struct {
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Isin     *string `json:"isin"`
	Symbol   *string `json:"symbol"`
	Currency string  `json:"currency"`
}

func ParseSecurity(p *form.Parser) SecurityInput {
	return SecurityInput{
		Name: p.Str("name").Trim().Min(1, "Name is required.").Max(120, "Name must be at most 120 characters.").Get(),
		Kind: p.Str("kind").OneOf(SecurityKinds, "Choose a type.").Get(),
		Isin: p.Opt("isin").Trim().Upper().Then().
			Match(isinShape, "An ISIN has 12 characters: 2 letters, 9 letters or digits and a check digit.").
			Refine(func(v string) bool { return !isinShape.MatchString(v) || IsValidISIN(v) }, "This ISIN's check digit is wrong.").Ptr(),
		Symbol: p.Opt("symbol").Trim().Upper().Then().
			Match(symbolPattern, "Symbol may contain letters, digits and . ^ = _ - (up to 24 characters).").Ptr(),
		Currency: p.Str("currency").Currency().Get(),
	}
}

// MaxSplitTerm is the largest number in a split ratio; it keeps the ratio's
// scaled approximation above zero.
const MaxSplitTerm = 1_000_000

// TradeInput: fees and amount are in the account's currency, price in the
// security's. A split carries only its ratio, entered as whole numbers
// SplitNew : SplitOld (2:1 split, 1:3 reverse split), stored exactly and
// mirrored into Quantity; a bare quantity ratio is stored without them.
type TradeInput struct {
	SecurityID string  `json:"securityId"`
	Date       string  `json:"date"`
	Note       *string `json:"note"`
	Side       string  `json:"side"`
	Quantity   int64   `json:"quantity"`
	Price      int64   `json:"price"`
	Fees       int64   `json:"fees"`
	Amount     int64   `json:"amount"`
	SplitNew   *int64  `json:"splitNew"`
	SplitOld   *int64  `json:"splitOld"`
}

func splitTerm(p *form.Parser, field, raw, label string) *int64 {
	text := js.Trim(raw)
	n, err := strconv.ParseInt(text, 10, 64)
	if !digitsPattern.MatchString(text) || err != nil || n < 1 || n > MaxSplitTerm {
		p.Fail(field, "Enter "+label+" as a whole number from 1 to 1,000,000.")
		return nil
	}
	return &n
}

// ParseTrade reads a buy, a sell or a split of an account in the given currency.
func ParseTrade(accountCurrency string) func(p *form.Parser) TradeInput {
	return func(p *form.Parser) TradeInput {
		var in TradeInput
		raw, _ := p.Raw("side")
		side, _ := raw.(string)
		if side != Buy && side != Sell && side != Split {
			p.Abort("side", "Choose buy, sell or split.")
			return in
		}
		in.Side = side
		in.SecurityID = form.ID(p, "securityId")
		in.Date = form.Date(p, "date")
		in.Note = form.OptionalText(p, "note", 1000, "Note")
		if side != Split {
			in.Quantity = form.Convert(p.Str("quantity"), positive("Quantity"))
			in.Price = form.Convert(p.Str("price"), positive("Price"))
			in.Fees = form.Convert(p.Maybe("fees"), func(v string) (int64, string) {
				v = js.Trim(v)
				if v == "" {
					return 0, ""
				}
				fees, problem := form.ParseMoney(v, accountCurrency)
				if problem == "" && fees < 0 {
					problem = "Fees must not be negative."
				}
				return fees, problem
			})
			amount := p.Str("amount").Amount(accountCurrency, true)
			if amount < 0 {
				p.Fail("amount", "Amount must be greater than zero.")
			}
			in.Amount = amount
			return in
		}
		rawNew, rawOld, rawQuantity := p.Maybe("splitNew").Get(), p.Maybe("splitOld").Get(), p.Maybe("quantity").Get()
		if !p.OK() {
			return in
		}
		if js.Trim(rawNew) != "" || js.Trim(rawOld) != "" {
			splitNew := splitTerm(p, "splitNew", rawNew, "the new share count")
			splitOld := splitTerm(p, "splitOld", rawOld, "the old share count")
			if splitNew != nil && splitOld != nil {
				in.SplitNew, in.SplitOld = splitNew, splitOld
				in.Quantity = must(quantity.ScaleBy(one, big.NewInt(*splitNew), big.NewInt(*splitOld)))
			}
			return in
		}
		n, problem := positive("Split ratio")(rawQuantity)
		if problem != "" {
			p.Fail("splitNew", "Enter the split as new : old, e.g. 2 : 1.")
		}
		in.Quantity = n
		return in
	}
}

type PriceInput struct {
	Date  string `json:"date"`
	Price int64  `json:"price"`
}

func ParsePrice(p *form.Parser) PriceInput {
	return PriceInput{Date: form.Date(p, "date"), Price: form.Convert(p.Str("price"), positive("Price"))}
}

// ParseMarketDataEnabled reads the opt-in checkbox of the market data settings.
func ParseMarketDataEnabled(p *form.Parser) bool {
	v := p.Maybe("enabled").Get()
	return v == "on" || v == "true"
}
