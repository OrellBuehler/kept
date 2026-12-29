package pdfread

import (
	"strings"
	"testing"

	"github.com/klippa-app/go-pdfium/responses"
)

func TestRowLength(t *testing.T) {
	piece := func(text string, left, top float64) *responses.GetPageTextStructuredRect {
		return &responses.GetPageTextStructuredRect{
			Text: text, PointPosition: responses.CharPosition{Left: left, Right: left + 10, Top: top, Bottom: top - 10},
		}
	}
	rows := rowsOf([]*responses.GetPageTextStructuredRect{
		piece(strings.Repeat("ä", maxRowLength), 0, 100), piece("65", 0, 50), piece("100'000", 40, 50),
	})
	if want := strings.Repeat("ä", maxRowLength/2); len(rows) != 2 || rows[0] != want || rows[1] != "65\t100'000" {
		t.Errorf("got %d rows: %q", len(rows), rows)
	}
}
