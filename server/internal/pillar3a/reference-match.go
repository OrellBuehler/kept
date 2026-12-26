package pillar3a

import "github.com/OrellBuehler/kept/server/internal/reference"

// whitespace is every character reference.Normalize strips. The SQL version
// replaces exactly these, so detection (contributions) and exclusion (month
// summary, review) never disagree, and both agree with how the deposit
// references are stored.
var whitespace = []string{
	"\t", "\n", "\v", "\f", "\r", " ", "\u00a0", "\u1680", "\u2000", "\u2001",
	"\u2002", "\u2003", "\u2004", "\u2005", "\u2006", "\u2007", "\u2008", "\u2009",
	"\u200a", "\u2028", "\u2029", "\u202f", "\u205f", "\u3000", "\ufeff",
}

// MatchReference is the matching form of a payment reference: upper-case, without whitespace.
func MatchReference(input string) string { return reference.Normalize(input) }

// MatchReferenceSQL is MatchReference for a reference column: the expression
// and its arguments.
func MatchReferenceSQL(column string) (string, []any) {
	// Bound parameters: char() is SQLite-only and chr() PostgreSQL-only.
	expr := "upper(" + column + ")"
	args := make([]any, len(whitespace))
	for i, ch := range whitespace {
		expr = "replace(" + expr + ", ?, '')"
		args[i] = ch
	}
	return expr, args
}
