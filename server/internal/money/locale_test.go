package money

import "testing"

func TestFormatIn(t *testing.T) {
	for _, c := range []struct {
		value                int64
		code, locale, expect string
	}{
		{123456789, "CHF", "en-GB", "CHF\u00a01,234,567.89"},
		{-123450, "CHF", "en-US", "-CHF\u00a01,234.50"},
		{123450, "USD", "en-GB", "US$1,234.50"},
		{123450, "USD", "en-US", "$1,234.50"},
		{123450, "XOF", "en-GB", "F\u202fCFA\u00a0123,450"},
		{123456789, "CHF", "de-CH", "CHF\u00a01'234'567.89"},
		{-5, "EUR", "de-CH", "EUR-0.05"},
		{123450, "USD", "de-CH", "$\u00a01'234.50"},
		{-123450, "EUR", "de-DE", "-1.234,50\u00a0€"},
		{12345, "JPY", "de-DE", "12.345\u00a0¥"},
		{123450, "KWD", "de-DE", "123,450\u00a0KWD"},
		{-123450, "USD", "fr-CH", "-1'234.50\u00a0$US"},
		{123450, "EUR", "xx", "€1,234.50"},
	} {
		if got := FormatIn(c.value, c.code, c.locale); got != c.expect {
			t.Errorf("%d %s in %s: %q, want %q", c.value, c.code, c.locale, got, c.expect)
		}
	}
}
