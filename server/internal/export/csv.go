// Package export writes the user's data as files to download.
package export

import (
	"regexp"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/money"
)

// CsvNumber is a plain decimal with "."; kept apart from text so that it is
// never escaped or quoted.
type CsvNumber struct {
	Number string `json:"number"`
}

func CsvAmount(value int64, currency string) CsvNumber {
	return CsvNumber{money.Decimal(value, money.Exponent(currency))}
}

// formula is a first character that makes a spreadsheet read a cell as a formula.
var formula = regexp.MustCompile(`^[=+\-@\t\r]`)

func textCell(value string) string {
	if formula.MatchString(value) {
		value = "'" + value
	}
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

// ToCsv writes a CSV file as spreadsheets open it: UTF-8 with BOM, CRLF, one
// header row. A cell is nil, a string, a *string or a CsvNumber. The locale
// decides the decimal mark and what a spreadsheet splits columns on.
func ToCsv(header []string, rows [][]any, locale string) string {
	mark, delimiter := ".", ","
	switch locale {
	case "de-CH":
		delimiter = ";"
	case "de-DE", "fr-CH":
		mark, delimiter = ",", ";"
	}
	var b strings.Builder
	b.WriteString("\ufeff")
	head := make([]string, len(header))
	for i, h := range header {
		head[i] = textCell(h)
	}
	b.WriteString(strings.Join(head, delimiter) + "\r\n")
	number := func(n string) string { return strings.Replace(n, ".", mark, 1) }
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			switch c := cell.(type) {
			case string:
				cells[i] = textCell(c)
			case *string:
				if c != nil {
					cells[i] = textCell(*c)
				}
			case CsvNumber:
				cells[i] = number(c.Number)
			case map[string]any: // a CsvNumber read from JSON
				n, _ := c["number"].(string)
				cells[i] = number(n)
			}
		}
		b.WriteString(strings.Join(cells, delimiter) + "\r\n")
	}
	return b.String()
}
