package importers

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

var (
	Delimiters  = []string{"auto", ",", ";", "\t", "|"}
	Encodings   = []string{"auto", "utf-8", "utf-16le", "windows-1252", "iso-8859-1"}
	DateFormats = []string{"YYYY-MM-DD", "DD.MM.YYYY", "DD/MM/YYYY", "MM/DD/YYYY", "DD.MM.YY", "YYYYMMDD"}
)

// ColumnRef addresses a column by its header name (trimmed, case-insensitive)
// or by its 0-based index. Without a header line only indexes work; numeric
// strings such as "3" are accepted as indexes for convenience.
type ColumnRef struct {
	Name    string
	Index   int
	ByIndex bool
}

func Named(name string) *ColumnRef { return &ColumnRef{Name: name} }

func (r ColumnRef) RawJSON() []byte {
	if r.ByIndex {
		return []byte(strconv.Itoa(r.Index))
	}
	return jsonx.Marshal(r.Name)
}

func (r ColumnRef) MarshalJSON() ([]byte, error) { return r.RawJSON(), nil }

func (r *ColumnRef) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		*r = ColumnRef{}
		return json.Unmarshal(b, &r.Name)
	}
	n, err := strconv.Atoi(string(b))
	*r = ColumnRef{Index: n, ByIndex: true}
	return err
}

type Columns struct {
	BookingDate      *ColumnRef  `json:"bookingDate"`
	ValueDate        *ColumnRef  `json:"valueDate,omitempty"`
	Amount           *ColumnRef  `json:"amount,omitempty"`
	Credit           *ColumnRef  `json:"credit,omitempty"`
	Debit            *ColumnRef  `json:"debit,omitempty"`
	Indicator        *ColumnRef  `json:"indicator,omitempty"`
	Currency         *ColumnRef  `json:"currency,omitempty"`
	OriginalAmount   *ColumnRef  `json:"originalAmount,omitempty"`
	OriginalCurrency *ColumnRef  `json:"originalCurrency,omitempty"`
	CounterpartyName *ColumnRef  `json:"counterpartyName,omitempty"`
	CounterpartyIban *ColumnRef  `json:"counterpartyIban,omitempty"`
	Description      []ColumnRef `json:"description,omitempty"`
	Reference        *ColumnRef  `json:"reference,omitempty"`
	ExternalID       *ColumnRef  `json:"externalId,omitempty"`
	Balance          *ColumnRef  `json:"balance,omitempty"`
}

type columnUse struct {
	key  string
	refs []ColumnRef
}

var columnKeys = []string{"bookingDate", "valueDate", "amount", "credit", "debit", "indicator", "currency",
	"originalAmount", "originalCurrency", "counterpartyName", "counterpartyIban", "description", "reference",
	"externalId", "balance"}

// single are the fields that take one column, by name.
func (c *Columns) single() map[string]**ColumnRef {
	return map[string]**ColumnRef{
		"bookingDate": &c.BookingDate, "valueDate": &c.ValueDate, "amount": &c.Amount, "credit": &c.Credit,
		"debit": &c.Debit, "indicator": &c.Indicator, "currency": &c.Currency, "originalAmount": &c.OriginalAmount,
		"originalCurrency": &c.OriginalCurrency, "counterpartyName": &c.CounterpartyName,
		"counterpartyIban": &c.CounterpartyIban, "reference": &c.Reference, "externalId": &c.ExternalID,
		"balance": &c.Balance,
	}
}

// uses lists the mapped columns in the order of the profile.
func (c Columns) uses() []columnUse {
	single := c.single()
	var out []columnUse
	for _, key := range columnKeys {
		if key == "description" {
			if c.Description != nil {
				out = append(out, columnUse{key, c.Description})
			}
		} else if ref := *single[key]; ref != nil {
			out = append(out, columnUse{key, []ColumnRef{*ref}})
		}
	}
	return out
}

// CsvMappingProfile says how to read the columns of one bank's CSV or XLSX export.
type CsvMappingProfile struct {
	Delimiter string `json:"delimiter"`
	Encoding  string `json:"encoding"`
	// 1-based line of the header row; 0 means the file has no header. Lines above it are ignored.
	HeaderRow int `json:"headerRow"`
	// Number of trailing non-blank rows to ignore (e.g. totals lines).
	SkipFooterRows int    `json:"skipFooterRows"`
	DateFormat     string `json:"dateFormat"`
	// Two-digit years (DD.MM.YY): yy < pivot is 20yy, yy >= pivot is 19yy.
	TwoDigitYearPivot  int    `json:"twoDigitYearPivot"`
	DecimalSeparator   string `json:"decimalSeparator"`
	ThousandsSeparator string `json:"thousandsSeparator"`
	AmountMode         string `json:"amountMode"`
	// Flip the sign of every amount (exports where debits are positive).
	InvertSign bool `json:"invertSign"`
	// Indicator values (case-insensitive) that mark a credit / a debit.
	IndicatorCreditValues []string `json:"indicatorCreditValues"`
	IndicatorDebitValues  []string `json:"indicatorDebitValues"`
	// Fixed currency, used when there is no currency column or the cell is empty.
	DefaultCurrency *string `json:"defaultCurrency,omitempty"`
	Columns         Columns `json:"columns"`
}

// ProfileIssue is one problem of a mapping profile; Path names the field, dot-separated.
type ProfileIssue struct {
	Path    string
	Message string
}

// ProfileError lists everything wrong with a profile (never the submitted values
// of valid fields).
type ProfileError struct{ Issues []ProfileIssue }

// Lines are the issues as "path: message".
func (e *ProfileError) Lines() []string {
	out := make([]string, len(e.Issues))
	for i, issue := range e.Issues {
		out[i] = issue.Message
		if issue.Path != "" {
			out[i] = issue.Path + ": " + issue.Message
		}
	}
	return out
}

func (e *ProfileError) Error() string { return strings.Join(e.Lines(), "; ") }

// ordered decodes JSON keeping the order of object keys, which decides the order
// of the unrecognized ones in the message.
func ordered(raw []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	var value func() (any, error)
	value = func() (any, error) {
		t, err := d.Token()
		if err != nil {
			return nil, err
		}
		switch t {
		case json.Delim('{'):
			out := jsonx.Object{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return nil, err
				}
				v, err := value()
				if err != nil {
					return nil, err
				}
				key, _ := k.(string)
				if i := slices.IndexFunc(out, func(m jsonx.Member) bool { return m.Key == key }); i >= 0 {
					out[i].Value = v
				} else {
					out = append(out, jsonx.Member{Key: key, Value: v})
				}
			}
			_, err = d.Token()
			return out, err
		case json.Delim('['):
			out := []any{}
			for d.More() {
				v, err := value()
				if err != nil {
					return nil, err
				}
				out = append(out, v)
			}
			_, err = d.Token()
			return out, err
		}
		return t, nil
	}
	v, err := value()
	if err == nil {
		if _, more := d.Token(); more != io.EOF {
			err = errors.New("unexpected data after the value")
		}
	}
	return v, err
}

// profileCheck collects issues. aborted: a value has the wrong type, so the
// rules across fields are not looked at.
type profileCheck struct {
	issues  []ProfileIssue
	aborted bool
}

func (c *profileCheck) issue(path, message string) {
	c.issues = append(c.issues, ProfileIssue{path, message})
}

func (c *profileCheck) fatal(path, message string) {
	c.issue(path, message)
	c.aborted = true
}

func typeName(v any, present bool) string {
	if !present {
		return "undefined"
	}
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64, int, int64, json.Number:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	}
	return "object"
}

func (c *profileCheck) expected(path, want string, v any, present bool) {
	c.fatal(path, "Invalid input: expected "+want+", received "+typeName(v, present))
}

func (c *profileCheck) oneOf(path string, v any, present bool, options []string, fallback string) string {
	if !present && fallback != "" {
		return fallback
	}
	if s, ok := v.(string); ok && slices.Contains(options, s) {
		return s
	}
	quoted := make([]string, len(options))
	for i, o := range options {
		quoted[i] = `"` + o + `"`
	}
	c.fatal(path, "Invalid option: expected one of "+strings.Join(quoted, "|"))
	s, _ := v.(string)
	return s
}

func numberOf(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

const maxSafeInteger = 1<<53 - 1

// integer checks a whole number of at least 0 and, when hi >= 0, at most hi.
func (c *profileCheck) integer(path string, v any, present bool, fallback, hi int) int {
	if !present {
		return fallback
	}
	n, ok := numberOf(v)
	if !ok {
		c.expected(path, "number", v, true)
		return fallback
	}
	if n != float64(int64(n)) && n > -maxSafeInteger && n < maxSafeInteger {
		c.expected(path, "int", v, true)
		return fallback
	}
	if n > maxSafeInteger {
		c.issue(path, "Too big: expected int to be <=9007199254740991")
	}
	if n < -maxSafeInteger {
		c.issue(path, "Too small: expected int to be >=-9007199254740991")
	}
	if n < 0 {
		c.issue(path, "Too small: expected number to be >=0")
	}
	if hi >= 0 && n > float64(hi) {
		c.issue(path, "Too big: expected number to be <="+strconv.Itoa(hi))
	}
	return int(min(max(n, -maxSafeInteger), maxSafeInteger))
}

// columnRef checks a column name or index. matched is false when v is neither,
// which the caller reports.
func (c *profileCheck) columnRef(path string, v any) (ref ColumnRef, matched bool) {
	if s, ok := v.(string); ok {
		if s == "" {
			c.issue(path, "Too small: expected string to have >=1 characters")
		}
		return ColumnRef{Name: s}, true
	}
	n, ok := numberOf(v)
	if !ok || n != float64(int64(n)) && n > -maxSafeInteger && n < maxSafeInteger {
		return ColumnRef{}, false
	}
	if n > maxSafeInteger {
		c.issue(path, "Too big: expected int to be <=9007199254740991")
	}
	if n < -maxSafeInteger {
		c.issue(path, "Too small: expected int to be >=-9007199254740991")
	}
	if n < 0 {
		c.issue(path, "Too small: expected number to be >=0")
	}
	return ColumnRef{Index: int(min(max(n, -maxSafeInteger), maxSafeInteger)), ByIndex: true}, true
}

// columnList accepts one column or a non-empty list of them.
func (c *profileCheck) columnList(path string, v any) []ColumnRef {
	a, ok := v.([]any)
	if !ok {
		ref, matched := c.columnRef(path, v)
		if !matched {
			c.fatal(path, "Invalid input")
		}
		return []ColumnRef{ref}
	}
	if len(a) == 0 {
		c.issue(path, "Too small: expected array to have >=1 items")
		return []ColumnRef{}
	}
	mark, aborted := len(c.issues), c.aborted
	out := []ColumnRef{}
	for i, x := range a {
		ref, matched := c.columnRef(path+"."+strconv.Itoa(i), x)
		if !matched {
			c.issues, c.aborted = c.issues[:mark], aborted
			c.fatal(path, "Invalid input")
			return nil
		}
		out = append(out, ref)
	}
	return out
}

func (c *profileCheck) words(path string, v any, present bool, fallback ...string) []string {
	if !present {
		return fallback
	}
	a, ok := v.([]any)
	if !ok {
		c.expected(path, "array", v, true)
		return fallback
	}
	out := []string{}
	for i, x := range a {
		p := path + "." + strconv.Itoa(i)
		s, ok := x.(string)
		if !ok {
			c.expected(p, "string", x, true)
			if l, isList := x.([]any); isList && len(l) == 0 {
				c.issue(p, "Too small: expected array to have >=1 items")
			}
			continue
		}
		if s == "" {
			c.issue(p, "Too small: expected string to have >=1 characters")
		}
		out = append(out, s)
	}
	return out
}

func (c *profileCheck) unrecognized(path string, m jsonx.Object, known []string) {
	var unknown []string
	for _, f := range m {
		if !slices.Contains(known, f.Key) {
			unknown = append(unknown, `"`+f.Key+`"`)
		}
	}
	switch len(unknown) {
	case 0:
	case 1:
		c.issue(path, "Unrecognized key: "+unknown[0])
	default:
		c.issue(path, "Unrecognized keys: "+strings.Join(unknown, ", "))
	}
}

func lookup(m jsonx.Object, key string) (any, bool) {
	i := slices.IndexFunc(m, func(f jsonx.Member) bool { return f.Key == key })
	if i < 0 {
		return nil, false
	}
	return m[i].Value, true
}

var (
	currencyInput = regexp.MustCompile(`^[A-Za-z]{3}$`)
	digitsOnly    = regexp.MustCompile(`^\d+$`)
)

var profileKeys = []string{"delimiter", "encoding", "headerRow", "skipFooterRows", "dateFormat", "twoDigitYearPivot",
	"decimalSeparator", "thousandsSeparator", "amountMode", "invertSign", "indicatorCreditValues",
	"indicatorDebitValues", "defaultCurrency", "columns"}

// ParseMappingProfile validates a profile given as JSON (json.RawMessage or
// []byte), as decoded JSON, or as anything that marshals to it, and fills in the
// defaults. The error is a *ProfileError.
func ParseMappingProfile(input any) (CsvMappingProfile, error) {
	var raw []byte
	switch x := input.(type) {
	case json.RawMessage:
		raw = x
	case []byte:
		raw = x
	default:
		raw = jsonx.Marshal(input)
	}
	var p CsvMappingProfile
	v, err := ordered(raw)
	if err != nil {
		return p, &ProfileError{[]ProfileIssue{{"", "Invalid input: expected object, received undefined"}}}
	}
	c := &profileCheck{}
	m, ok := v.(jsonx.Object)
	if !ok {
		c.expected("", "object", v, true)
		return p, &ProfileError{c.issues}
	}
	get := func(key string) (any, bool) { return lookup(m, key) }
	choice := func(key string, options []string, fallback string) string {
		x, present := get(key)
		return c.oneOf(key, x, present, options, fallback)
	}
	number := func(key string, fallback, hi int) int {
		x, present := get(key)
		return c.integer(key, x, present, fallback, hi)
	}
	p.Delimiter = choice("delimiter", Delimiters, "auto")
	p.Encoding = choice("encoding", Encodings, "auto")
	p.HeaderRow = number("headerRow", 1, -1)
	p.SkipFooterRows = number("skipFooterRows", 0, -1)
	p.DateFormat = choice("dateFormat", DateFormats, "YYYY-MM-DD")
	p.TwoDigitYearPivot = number("twoDigitYearPivot", 70, 100)
	p.DecimalSeparator = choice("decimalSeparator", []string{".", ","}, ".")
	if x, present := get("thousandsSeparator"); present {
		p.ThousandsSeparator = c.oneOf("thousandsSeparator", x, true, []string{"'", ",", ".", " ", ""}, "")
	}
	p.AmountMode = choice("amountMode", []string{"single", "single_with_indicator", "split"}, "")
	if x, present := get("invertSign"); present {
		if b, ok := x.(bool); ok {
			p.InvertSign = b
		} else {
			c.expected("invertSign", "boolean", x, true)
		}
	}
	credit, hasCredit := get("indicatorCreditValues")
	p.IndicatorCreditValues = c.words("indicatorCreditValues", credit, hasCredit, "CRDT", "Credit", "CR", "C")
	debit, hasDebit := get("indicatorDebitValues")
	p.IndicatorDebitValues = c.words("indicatorDebitValues", debit, hasDebit, "DBIT", "Debit", "DR", "D")
	if x, present := get("defaultCurrency"); present {
		if s, ok := x.(string); !ok {
			c.expected("defaultCurrency", "string", x, true)
		} else if currencyInput.MatchString(s) {
			upper := js.Upper(s)
			p.DefaultCurrency = &upper
		} else {
			c.issue("defaultCurrency", "Currency must be a 3-letter ISO 4217 code")
			p.DefaultCurrency = &s
		}
	}

	cols, present := get("columns")
	if object, ok := cols.(jsonx.Object); !ok {
		c.expected("columns", "object", cols, present)
	} else {
		single := p.Columns.single()
		for _, key := range columnKeys {
			x, present := lookup(object, key)
			path := "columns." + key
			switch {
			case !present && key == "bookingDate":
				c.fatal(path, "Invalid input")
			case !present:
			case key == "description":
				p.Columns.Description = c.columnList(path, x)
			default:
				ref, matched := c.columnRef(path, x)
				if !matched {
					c.fatal(path, "Invalid input")
				}
				*single[key] = &ref
			}
		}
		c.unrecognized("columns", object, columnKeys)
	}
	c.unrecognized("", m, profileKeys)

	if !c.aborted {
		c.across(&p)
	}
	if len(c.issues) > 0 {
		return CsvMappingProfile{}, &ProfileError{c.issues}
	}
	return p, nil
}

func (c *profileCheck) across(p *CsvMappingProfile) {
	if p.DecimalSeparator == p.ThousandsSeparator {
		c.issue("thousandsSeparator", "Thousands separator must differ from the decimal separator")
	}
	cols := p.Columns
	if p.AmountMode == "single" && cols.Amount == nil {
		c.issue("columns.amount", "amountMode 'single' needs columns.amount")
	}
	if p.AmountMode == "single_with_indicator" {
		if cols.Amount == nil {
			c.issue("columns.amount", "amountMode 'single_with_indicator' needs columns.amount")
		}
		if cols.Indicator == nil {
			c.issue("columns.indicator", "amountMode 'single_with_indicator' needs columns.indicator")
		}
	}
	if p.AmountMode == "split" && cols.Credit == nil && cols.Debit == nil {
		c.issue("columns.credit", "amountMode 'split' needs columns.credit and/or columns.debit")
	}
	if cols.Currency == nil && p.DefaultCurrency == nil {
		c.issue("defaultCurrency", "Either columns.currency or defaultCurrency is required")
	}
	if (cols.OriginalAmount == nil) != (cols.OriginalCurrency == nil) {
		c.issue("columns.originalAmount", "originalAmount and originalCurrency must be mapped together")
	}
	if p.HeaderRow == 0 {
		for _, use := range cols.uses() {
			for _, ref := range use.refs {
				if !ref.ByIndex && !digitsOnly.MatchString(ref.Name) {
					c.issue("columns."+use.key, `Column "`+ref.Name+`" is addressed by name but headerRow is 0; use a 0-based index`)
				}
			}
		}
	}
}
