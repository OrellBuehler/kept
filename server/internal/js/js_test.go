package js

import (
	"slices"
	"testing"
)

// sorted is the order localeCompare gives in the server this one replaces.
var sorted = []string{
	"",
	" a",
	"\u00a0a",
	"-",
	"\u2013",
	"\u2014",
	"(x)",
	"#1",
	"🍎",
	"$",
	"1",
	"10",
	"2",
	"a",
	"A",
	"\u00c0",
	"a b",
	"a_b",
	"a-b",
	"A1",
	"A10",
	"A2",
	"ab",
	"apfel",
	"Apfel",
	"\u00c4pfel",
	"b",
	"B",
	"CHF",
	"co op",
	"Co-op",
	"Coop",
	"eclair",
	"\u00e9clair",
	"i",
	"I",
	"\u0130",
	"\u0131",
	"migros",
	"Migros",
	"n",
	"\u00f1",
	"o",
	"O",
	"\u00f6",
	"\u00d6",
	"Rent & Co",
	"Rent, Co",
	"Rent/Co",
	"ss",
	"\u00df",
	"Strasse",
	"Stra\u00dfe",
	"uber",
	"\u00dcbrige",
	"x",
	"zebra",
	"Z\u00fcrich",
}

func TestCompare(t *testing.T) {
	got := slices.Clone(sorted)
	slices.Reverse(got)
	slices.SortStableFunc(got, Compare)
	if !slices.Equal(got, sorted) {
		t.Errorf("got %q", got)
	}
}

func TestUTF16(t *testing.T) {
	if n := Len("a😀é"); n != 4 {
		t.Errorf("Len = %d, want 4", n)
	}
	if s := Head("a😀é", 3); s != "a😀" {
		t.Errorf("Head = %q", s)
	}
	if s := Trim("\u00a0 x\ufeff\n"); s != "x" {
		t.Errorf("Trim = %q", s)
	}
	if n := Round(-2.5); n != -2 {
		t.Errorf("Round(-2.5) = %v, want -2", n)
	}
}
