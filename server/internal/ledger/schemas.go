package ledger

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/money"
)

var (
	AccountTypes = []string{"current", "savings", "credit_card", "investment", "pension", "pillar_3a", "cash", "property", "mortgage", "loan", "other"}
	// LoanAccountTypes are debts paid off over years: entered as what is owed, with a minus.
	LoanAccountTypes = []string{"mortgage", "loan"}
	// NoticeAccountTypes are the types a withdrawal notice can apply to.
	NoticeAccountTypes = []string{"current", "savings", "cash", "other"}
	WithdrawalPeriods  = []string{"month", "year"}
)

// isGoalAccountType: savings goals sit on accounts that hold money to spend.
func isGoalAccountType(t string) bool {
	return t != "credit_card" && t != "property" && !slices.Contains(LoanAccountTypes, t)
}

// Patch is a field a client may leave out: left out it is not Set and the
// stored value stays, or a new row has none.
type Patch struct {
	Set   bool
	Value *string
}

// Of is a Patch that sets the value, nil for none.
func Of(v *string) Patch { return Patch{true, v} }

func (p *Patch) UnmarshalJSON(b []byte) error {
	p.Set = true
	return json.Unmarshal(b, &p.Value)
}

// --- institutions -------------------------------------------------------------

type InstitutionInput struct {
	Name  string  `json:"name"`
	BIC   *string `json:"bic"`
	Color *string `json:"color"`
	// WebsiteURL may be left out by callers that predate it: a create stores no
	// link, an update keeps the stored one.
	WebsiteURL Patch `json:"websiteUrl"`
}

var (
	bicPattern        = regexp.MustCompile(`^[A-Z]{4}[A-Z]{2}[A-Z0-9]{2}([A-Z0-9]{3})?$`)
	institutionColors = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

func ParseInstitution(p *form.Parser) InstitutionInput {
	name := p.Str("name").Trim().Min(1, "Name is required.").Max(80, "Name must be at most 80 characters.").Get()
	bic := p.Opt("bic").Trim().Upper().Then().Match(bicPattern, "BIC must be 8 or 11 characters.").Ptr()
	color := p.Opt("color").Trim().Match(institutionColors, "Color must look like #1a2b3c.")
	if color.OK() {
		color.Lower()
	}
	return InstitutionInput{Name: name, BIC: bic, Color: color.Ptr(), WebsiteURL: Of(form.OptionalWebURL(p, "websiteUrl"))}
}

// --- accounts -----------------------------------------------------------------

// AccountInput is what the ledger takes to create or update an account.
type AccountInput struct {
	InstitutionID  *string `json:"institutionId"`
	Name           string  `json:"name"`
	Type           string  `json:"type"`
	Currency       string  `json:"currency"`
	IBAN           *string `json:"iban"`
	OpeningBalance int64   `json:"openingBalance"`
	OpeningDate    *string `json:"openingDate"`
	// ShareBps is the ownership share; 0 stands for the whole.
	ShareBps       int64   `json:"shareBps"`
	SharedWith     *string `json:"sharedWith"`
	ContractNumber *string `json:"contractNumber"`
	WebsiteURL     Patch   `json:"websiteUrl"`
	// DepositIBAN is the IBAN to pay into when the account has none of its own.
	// Left out, the stored one stays.
	DepositIBAN          Patch   `json:"depositIban"`
	NoticeMonths         *int64  `json:"noticeMonths"`
	FreeWithdrawal       *int64  `json:"freeWithdrawal"`
	FreeWithdrawalPeriod *string `json:"freeWithdrawalPeriod"`
	SortOrder            *int64  `json:"sortOrder"`
	// FillFromTransfers nil leaves the stored value; a new account gets off.
	FillFromTransfers *bool `json:"fillFromTransfers"`
	TradesMoveCash    bool  `json:"tradesMoveCash"`
	// ConfirmRemoveMirrors only matters to updates: the server refuses to turn
	// FillFromTransfers off and delete the account's mirrors without it.
	ConfirmRemoveMirrors bool `json:"confirmRemoveMirrors"`
}

const fullShareBps = 10_000

var (
	monthsPattern    = regexp.MustCompile(`^\d{1,2}$`)
	sortOrderPattern = regexp.MustCompile(`^-?\d{1,6}$`)
)

func ParseAccount(p *form.Parser) AccountInput {
	var in AccountInput
	in.InstitutionID = form.OptionalID(p, "institutionId")
	in.Name = p.Str("name").Trim().Min(1, "Name is required.").Max(80, "Name must be at most 80 characters.").Get()
	in.Type = p.Str("type").OneOf(AccountTypes, "Choose an account type.").Get()
	in.Currency = p.Str("currency").Currency().Get()
	in.IBAN = p.Opt("iban").IBAN().Ptr()
	openingBalance := p.Maybe("openingBalance").Get()
	in.OpeningDate = form.OptionalDate(p, "openingDate")
	share := p.Maybe("share").Get()
	sharedWith := form.OptionalText(p, "sharedWith", 80, "Shared with")
	contractNumber := form.OptionalText(p, "contractNumber", 60, "Contract number")
	in.WebsiteURL = Of(form.OptionalWebURL(p, "websiteUrl"))
	depositIBAN := p.Opt("depositIban").IBAN().Ptr()
	p.Maybe("depositIbanField")
	noticeMonths := p.Opt("noticeMonths").Trim().Match(monthsPattern, "Enter a whole number of months.").
		Int(1, 60, "Enter 1 to 60 months.")
	freeWithdrawal := p.Maybe("freeWithdrawal").Get()
	period := p.Opt("freeWithdrawalPeriod").OneOf(WithdrawalPeriods, "Choose month or year.").Ptr()
	sortOrder := p.Opt("sortOrder").Trim().Match(sortOrderPattern, "Enter a whole number.")
	if sortOrder.OK() {
		n, _ := strconv.ParseInt(sortOrder.Get(), 10, 64)
		in.SortOrder = &n
	}
	fill := p.Maybe("fillFromTransfers").Ptr()
	p.Maybe("fillFromTransfersField")
	in.TradesMoveCash = p.Checkbox("tradesMoveCash")
	p.Maybe("tradesMoveCash")
	in.ConfirmRemoveMirrors = p.Checkbox("confirmRemoveMirrors")
	p.Maybe("confirmRemoveMirrors")
	if !p.OK() {
		return in
	}

	if raw := js.Trim(openingBalance); raw != "" {
		v, problem := form.ParseMoney(raw, in.Currency)
		if problem != "" {
			p.Fail("openingBalance", problem)
			return in
		}
		in.OpeningBalance = v
	}
	// Forms send nothing for an unchecked box, so only with the marker does a
	// missing field mean off.
	if fill != nil {
		on := *fill == "on" || *fill == "true" || *fill == "1"
		in.FillFromTransfers = &on
	} else if p.Has("fillFromTransfersField") {
		in.FillFromTransfers = new(bool)
	}
	pillar3a := in.Type == "pillar_3a"
	depositPosted := pillar3a || p.Has("depositIbanField")
	if !pillar3a && depositPosted && depositIBAN != nil && in.IBAN != nil && *depositIBAN == *in.IBAN {
		p.Fail("depositIban", "The top-up IBAN is for an IBAN that is not the account's own. Leave it empty when it is the same.")
		return in
	}
	if pillar3a && in.Currency != "CHF" {
		p.Fail("currency", "A pillar 3a account must be in CHF.")
		return in
	}
	in.ShareBps = fullShareBps
	if raw := js.Trim(share); !pillar3a && raw != "" {
		v, err := money.ParseSharePercent(raw)
		if err != nil {
			p.Fail("share", "Enter a share above 0 and up to 100, e.g. 50 or 33.33.")
			return in
		}
		in.ShareBps = v
	}
	rawFree := ""
	if slices.Contains(NoticeAccountTypes, in.Type) {
		in.NoticeMonths, in.FreeWithdrawalPeriod = noticeMonths, period
		rawFree = js.Trim(freeWithdrawal)
	}
	if rawFree != "" {
		v, problem := form.ParseMoney(rawFree, in.Currency)
		switch {
		case problem != "":
			p.Fail("freeWithdrawal", problem)
			return in
		case v < 0:
			p.Fail("freeWithdrawal", "The free withdrawal must not be negative.")
			return in
		case v != 0: // zero means no free amount
			in.FreeWithdrawal = &v
		}
	}
	switch {
	case in.FreeWithdrawal != nil && in.NoticeMonths == nil:
		p.Fail("freeWithdrawal", "A free withdrawal needs a notice period.")
		return in
	case in.FreeWithdrawal != nil && in.FreeWithdrawalPeriod == nil:
		p.Fail("freeWithdrawalPeriod", "Choose whether the free withdrawal is per month or per year.")
		return in
	}
	if in.FreeWithdrawal == nil || in.NoticeMonths == nil {
		in.FreeWithdrawal, in.FreeWithdrawalPeriod = nil, nil
	}
	if pillar3a {
		in.ContractNumber = contractNumber
		in.FillFromTransfers = new(bool)
		in.TradesMoveCash = false
	} else {
		in.SharedWith = sharedWith
	}
	if depositPosted {
		in.DepositIBAN = Of(depositIBAN)
	}
	return in
}

// --- transactions and balances ------------------------------------------------

// TransactionInput is a payment entered by hand; the amount is in the account's
// currency. An edit of an imported row or a mirror carries the note alone.
type TransactionInput struct {
	BookingDate      string  `json:"bookingDate"`
	ValueDate        *string `json:"valueDate"`
	Amount           int64   `json:"amount"`
	CounterpartyName *string `json:"counterpartyName"`
	CounterpartyIBAN *string `json:"counterpartyIban"`
	Description      *string `json:"description"`
	Reference        *string `json:"reference"`
	Note             *string `json:"note"`
}

func transactionNote(p *form.Parser) *string { return form.OptionalText(p, "note", 1000, "Note") }

func ParseTransaction(currency string) func(p *form.Parser) TransactionInput {
	return func(p *form.Parser) TransactionInput {
		return TransactionInput{
			BookingDate:      form.Date(p, "bookingDate"),
			ValueDate:        form.OptionalDate(p, "valueDate"),
			Amount:           p.Str("amount").Amount(currency, true),
			CounterpartyName: form.OptionalText(p, "counterpartyName", 140, "Counterparty"),
			CounterpartyIBAN: p.Opt("counterpartyIban").IBAN().Ptr(),
			Description:      form.OptionalText(p, "description", 500, "Description"),
			Reference:        form.OptionalText(p, "reference", 35, "Reference"),
			Note:             transactionNote(p),
		}
	}
}

var requestIDPattern = regexp.MustCompile(`^(?:[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}|0{8}-0{4}-0{4}-0{4}-0{12}|f{8}-f{4}-f{4}-f{4}-f{12})$`)

// ParseRequestID reads what a client sets that may send the same payment again,
// so that it is saved once.
func ParseRequestID(p *form.Parser) *string {
	return p.Maybe("requestId").Match(requestIDPattern, "This is not a request id.").Ptr()
}

// ParseTransactionNote is all an imported row accepts.
func ParseTransactionNote(p *form.Parser) TransactionInput {
	return TransactionInput{Note: transactionNote(p)}
}

type SnapshotInput struct {
	Date   string  `json:"date"`
	Amount int64   `json:"amount"`
	Note   *string `json:"note"`
}

func ParseSnapshot(currency string) func(p *form.Parser) SnapshotInput {
	return func(p *form.Parser) SnapshotInput {
		return SnapshotInput{
			Date:   form.Date(p, "date"),
			Amount: p.Str("amount").Amount(currency, false),
			Note:   form.OptionalText(p, "note", 1000, "Note"),
		}
	}
}

// --- list filters -------------------------------------------------------------

type TransactionFilters struct {
	From      *string `json:"from,omitempty"`
	To        *string `json:"to,omitempty"`
	Q         *string `json:"q,omitempty"`
	MinAmount *int64  `json:"minAmount,omitempty"`
	MaxAmount *int64  `json:"maxAmount,omitempty"`
	// AtLeast and AtMost compare with the absolute amount, so money in and out alike.
	AtLeast *int64 `json:"atLeast,omitempty"`
	AtMost  *int64 `json:"atMost,omitempty"`
}

// precision is the decimals an amount bound may have; more than any currency's minor unit.
const precision = 4

// BoundIn is a decimal bound in the minor units of a currency: a min rounds up,
// a max rounds down.
func BoundIn(raw, currency string, isMin bool) (int64, error) {
	fine, err := money.Parse(raw, precision)
	if err != nil {
		return 0, err
	}
	scale := int64(1)
	for range precision - min(money.Exponent(currency), precision) {
		scale *= 10
	}
	floor, remainder := fine/scale, fine%scale
	if remainder < 0 {
		floor--
	}
	if isMin && remainder != 0 {
		floor++
	}
	return floor, nil
}

func isAmountBound(raw string) bool {
	_, err := money.Parse(raw, precision)
	return err == nil
}

// plainAmountBound is the text of an atLeast/atMost bound without its sign.
func plainAmountBound(raw string) (string, bool) {
	if !isAmountBound(raw) {
		return "", false
	}
	if i := strings.IndexAny(raw, "+-"); i >= 0 {
		raw = raw[:i] + raw[i+1:]
	}
	return raw, true
}

const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

type ListValues struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Q       string `json:"q"`
	Min     string `json:"min"`
	Max     string `json:"max"`
	AtLeast string `json:"atLeast"`
	AtMost  string `json:"atMost"`
}

type ListQuery struct {
	Filters TransactionFilters `json:"filters"`
	// Raw are the values as typed, for re-filling the filter form.
	Raw ListValues `json:"raw"`
	// Errors: invalid filters are ignored and reported here, keyed by param name.
	Errors   form.Errors `json:"errors"`
	Page     int         `json:"page"`
	PageSize int         `json:"pageSize"`
}

var countPattern = regexp.MustCompile(`^\d{1,6}$`)

func param(params url.Values, name string) string { return js.Trim(params.Get(name)) }

func intParam(params url.Values, name string, fallback int) int {
	v := param(params, name)
	if !countPattern.MatchString(v) {
		return fallback
	}
	n, _ := strconv.Atoi(v)
	return n
}

const badDate = "Enter a date as YYYY-MM-DD."

// given is a filter value as typed, nil when the parameter was empty.
func given(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func dateBound(raw, name string, dst **string, errors *form.Errors) {
	if v := js.Trim(raw); raw != "" {
		if form.IsDate(v) {
			*dst = &v
		} else {
			errors.Add(name, badDate)
		}
	}
}

// ParseListQuery reads the filters of an account's payment list. defaultPageSize
// 0 is DefaultPageSize.
func ParseListQuery(params url.Values, currency string, defaultPageSize int) ListQuery {
	if defaultPageSize == 0 {
		defaultPageSize = DefaultPageSize
	}
	raw := ListValues{param(params, "from"), param(params, "to"), param(params, "q"), param(params, "min"), param(params, "max"),
		param(params, "atLeast"), param(params, "atMost")}
	out := ListQuery{Raw: raw, Errors: form.Errors{}}
	f := &out.Filters
	dateBound(raw.From, "from", &f.From, &out.Errors)
	dateBound(raw.To, "to", &f.To, &out.Errors)
	f.Q = given(js.Head(raw.Q, 200))
	for _, b := range []struct {
		name, raw string
		dst       **int64
	}{{"min", raw.Min, &f.MinAmount}, {"max", raw.Max, &f.MaxAmount}} {
		if b.raw == "" {
			continue
		}
		if v, problem := form.ParseMoney(b.raw, currency); problem == "" {
			*b.dst = &v
		} else {
			out.Errors.Add(b.name, problem)
		}
	}
	for _, b := range []struct {
		name, raw string
		isMin     bool
		dst       **int64
	}{{"atLeast", raw.AtLeast, true, &f.AtLeast}, {"atMost", raw.AtMost, false, &f.AtMost}} {
		if b.raw == "" {
			continue
		}
		if text, ok := plainAmountBound(b.raw); ok {
			if v, err := BoundIn(text, currency, b.isMin); err == nil {
				*b.dst = &v
				continue
			}
		}
		out.Errors.Add(b.name, form.BadAmount)
	}
	out.Page = max(1, intParam(params, "page", 1))
	out.PageSize = min(MaxPageSize, max(1, intParam(params, "pageSize", defaultPageSize)))
	return out
}
