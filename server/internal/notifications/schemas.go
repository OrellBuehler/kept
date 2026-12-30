package notifications

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/js"
)

var (
	digits       = regexp.MustCompile(`^[0-9]{1,4}$`)
	topicPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	// No dot at the ends or doubled; the same addresses the web and app forms accept.
	emailPattern = regexp.MustCompile(`^[A-Za-z0-9_'+\-]+(\.[A-Za-z0-9_'+\-]+)*@([A-Za-z0-9][A-Za-z0-9\-]*\.)+[A-Za-z]{2,}$`)
)

func on(v string) bool { return v == "on" || v == "true" || v == "1" }

func checkbox(p *form.Parser, name string) bool {
	v := p.Opt(name).Ptr()
	return v != nil && on(*v)
}

// newerCheckbox is a switch added after apps were released: they leave it out,
// which must keep what is stored, so the web form posts "off" for it.
func newerCheckbox(p *form.Parser, name string) *bool {
	v := p.Opt(name).Ptr()
	if v == nil {
		return nil
	}
	return new(on(*v))
}

func intInRange(p *form.Parser, name string, lo, hi int64, message string) int64 {
	f := p.Str(name).Trim().Match(digits, message)
	ok := f.OK()
	v := f.Get()
	if !ok {
		return 0
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < lo || n > hi {
		p.Fail(name, message)
	}
	return n
}

// newerDays is a number added after apps were released, like newerCheckbox.
func newerDays(p *form.Parser, name string, lo, hi int64, message string) *int64 {
	if !p.Has(name) {
		return nil
	}
	return new(intInRange(p, name, lo, hi, message))
}

func ParseSettings(p *form.Parser) SettingsInput {
	return SettingsInput{
		BillDueEnabled:     checkbox(p, "billDueEnabled"),
		BillDueDays:        intInRange(p, "billDueDays", 1, 60, "Enter 1 to 60 days."),
		BillOverdueEnabled: checkbox(p, "billOverdueEnabled"),
		BudgetEnabled:      checkbox(p, "budgetEnabled"),
		BudgetPercent:      intInRange(p, "budgetPercent", 1, 200, "Enter a percentage from 1 to 200."),
		StaleImportEnabled: checkbox(p, "staleImportEnabled"),
		StaleImportDays:    intInRange(p, "staleImportDays", 1, 365, "Enter 1 to 365 days."),
		LowBalanceEnabled:  newerCheckbox(p, "lowBalanceEnabled"),
		Pillar3aEnabled:    newerCheckbox(p, "pillar3aEnabled"),
		CancelByEnabled:    newerCheckbox(p, "cancelByEnabled"),
		CancelByDays:       newerDays(p, "cancelByDays", 1, 90, "Enter 1 to 90 days."),
	}
}

func address(p *form.Parser, name, message string) string {
	f := p.Str(name).Trim().Max(2048)
	if !f.OK() {
		return ""
	}
	v, ok := NormalizeURL(f.Get())
	if !ok {
		p.Fail(name, message)
	}
	return v
}

func optionalSecret(p *form.Parser, name string) string {
	v := p.Opt(name).Max(512, "At most 512 characters.").Ptr()
	if v == nil {
		return ""
	}
	return js.Trim(*v)
}

// ParseChannel reads the form of one channel kind.
func ParseChannel(kind string) func(p *form.Parser) ChannelConfig {
	return func(p *form.Parser) ChannelConfig {
		switch kind {
		case "ntfy":
			return ChannelConfig{
				ServerURL: address(p, "serverUrl", "Enter the address of your ntfy server, e.g. https://ntfy.sh."),
				Topic:     p.Str("topic").Trim().Match(topicPattern, "Use letters, digits, - and _ (up to 64).").Get(),
				Token:     optionalSecret(p, "token"),
			}
		case "webhook":
			return ChannelConfig{URL: address(p, "url", "Enter an http or https address."), Secret: optionalSecret(p, "secret")}
		}
		to := p.Str("to").Trim().Max(254)
		if to.OK() {
			to = to.Refine(func(v string) bool { return emailPattern.MatchString(v) && !strings.Contains(v, "'@") }, "Enter an email address.")
		}
		return ChannelConfig{To: to.Get()}
	}
}
