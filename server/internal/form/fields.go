package form

import (
	"fmt"
	"net/url"
	"regexp"

	"github.com/OrellBuehler/kept/server/internal/iban"
)

// Fields shared by the forms of several domains.

func ID(p *Parser, name string) string { return p.Str(name).Trim().Min(1, "Required.").Get() }

func OptionalID(p *Parser, name string) *string { return p.Opt(name).Trim().Min(1, "Required.").Ptr() }

func OptionalText(p *Parser, name string, max int, label string) *string {
	return p.Opt(name).Trim().Max(max, fmt.Sprintf("%s must be at most %d characters.", label, max)).Ptr()
}

func Date(p *Parser, name string) string { return p.Str(name).Date().Get() }

func OptionalDate(p *Parser, name string) *string { return p.Opt(name).Date().Ptr() }

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// Currency turns a field into an upper-case currency code.
func (f *Field) Currency() *Field {
	return f.Trim().Upper().Then().Match(currencyPattern, "Enter a 3-letter currency code.")
}

// IBAN turns a field into a valid IBAN without spaces.
func (f *Field) IBAN() *Field {
	return f.Map(iban.Normalize).Refine(iban.Valid, "Enter a valid IBAN.")
}

// OptionalWebURL is an absolute http(s) address of at most 300 characters.
func OptionalWebURL(p *Parser, name string) *string {
	return p.Opt(name).Trim().Max(300, "The link must be at most 300 characters.").Refine(func(v string) bool {
		u, err := url.Parse(v)
		return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
	}, "Enter a full web address starting with https://.").Ptr()
}
