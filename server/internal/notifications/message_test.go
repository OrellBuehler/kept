package notifications

import (
	"strings"
	"testing"
	"time"
)

// The expected texts are what a common mail library writes for the same input.
func TestCompose(t *testing.T) {
	at := time.Date(2026, 12, 26, 3, 26, 18, 0, time.UTC)
	head := func(from, subject, encoding string) string {
		return "From: " + from + "\r\nTo: you@example.com\r\n" + subject + "\r\nMessage-ID: <token@example.org>\r\nContent-Transfer-Encoding: " +
			encoding + "\r\nDate: Sat, 26 Dec 2026 03:26:18 +0000\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n"
	}
	for _, c := range []struct{ from, title, body, want string }{
		{"Kept <kept@example.org>", TestMessage.Title, TestMessage.Body,
			head("Kept <kept@example.org>", "Subject: Kept test notification", "7bit") + "If you can read this, this channel works.\r\n"},
		{"kept@example.org", "Konto läuft knapp — a much longer subject line that needs to be folded because it is very long indeed, really",
			"Zürich AG (CHF 12.50) is due.\nsecond line \n.dot\ttab  ",
			head("kept@example.org", "Subject: =?UTF-8?Q?Konto_l=C3=A4uft_knapp_=E2=80=94_a_much_?=\r\n =?UTF-8?Q?longer_subject_line_that_needs_to_be_fol?=\r\n =?UTF-8?Q?ded_because_it_is_very_long_indeed=2C_re?= =?UTF-8?Q?ally?=", "quoted-printable") +
				"Z=C3=BCrich AG (CHF 12.50) is due.\nsecond line=20\n.dot\ttab =20\r\n"},
		{`"Käpt, Home" <kept@example.org>`, strings.Repeat("x", 120), strings.Repeat("漢字", 10) + " ü",
			head("=?UTF-8?Q?K=C3=A4pt=2C_Home?= <kept@example.org>", "Subject:\r\n "+strings.Repeat("x", 120), "base64") +
				"5ryi5a2X5ryi5a2X5ryi5a2X5ryi5a2X5ryi5a2X5ryi5a2X5ryi5a2X5ryi5a2X5ryi5a2X5ryi\r\n5a2XIMO8\r\n"},
		{"My Kept <kept@example.org>", "Bill overdue", strings.Repeat("a", 100) + " CHF\u00a012.50",
			head("My Kept <kept@example.org>", "Subject: Bill overdue", "quoted-printable") +
				strings.Repeat("a", 75) + "=\r\n" + strings.Repeat("a", 25) + " CHF=C2=A012.50\r\n"},
	} {
		if got := compose(c.from, "you@example.com", Message{c.title, c.body}, at, "token"); got != c.want {
			t.Errorf("got  %q\nwant %q", got, c.want)
		}
	}
	if got := dotStuff("a\n.b\r\nc\r\n"); got != "a\r\n..b\r\nc\r\n" {
		t.Errorf("%q", got)
	}
}
