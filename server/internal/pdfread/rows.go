package pdfread

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
)

const (
	maxRowPages = 10
	// In bytes. The server itself reads the rows: no document makes that slow.
	maxRowsText  = 100_000
	maxRowLength = 1_000
	// A space this many times as wide as the text is high separates columns.
	columnGap = 1.2
)

func (e *engine) rows(data []byte) ([]string, error) {
	pages, err := e.load(data)
	if err != nil {
		return nil, err
	}
	rows, left := []string{}, maxRowsText
	for p := 1; p <= min(pages, maxRowPages) && left > 0; p++ {
		if overdue(e.deadline) {
			return nil, errTooSlow
		}
		page, err := e.pdf.GetPageTextStructured(&requests.GetPageTextStructured{
			Page: e.page(p), Mode: requests.GetPageTextStructuredModeRects,
		})
		if err != nil {
			return nil, errUnreadable
		}
		for _, row := range rowsOf(page.Rects) {
			if left -= len(row) + 1; left >= 0 {
				rows = append(rows, row)
			}
		}
	}
	return rows, nil
}

// rowsOf puts the pieces of text at the same height into one row, left to right.
func rowsOf(pieces []*responses.GetPageTextStructuredRect) []string {
	type row struct {
		middle, height float64
		pieces         []*responses.GetPageTextStructuredRect
	}
	top := func(p *responses.GetPageTextStructuredRect) float64 {
		return math.Max(p.PointPosition.Top, p.PointPosition.Bottom)
	}
	bottom := func(p *responses.GetPageTextStructuredRect) float64 {
		return math.Min(p.PointPosition.Top, p.PointPosition.Bottom)
	}
	pieces = slices.DeleteFunc(slices.Clone(pieces), func(p *responses.GetPageTextStructuredRect) bool {
		return strings.TrimSpace(p.Text) == ""
	})
	// PDF coordinates grow upwards.
	slices.SortStableFunc(pieces, func(a, b *responses.GetPageTextStructuredRect) int {
		return cmp.Compare(top(b)+bottom(b), top(a)+bottom(a))
	})
	var rows []*row
	for _, p := range pieces {
		middle, height := (top(p)+bottom(p))/2, top(p)-bottom(p)
		if n := len(rows); n > 0 && math.Abs(rows[n-1].middle-middle) < math.Max(rows[n-1].height, height)/2 {
			last := rows[n-1]
			last.pieces, last.height = append(last.pieces, p), math.Max(last.height, height)
			continue
		}
		rows = append(rows, &row{middle, height, []*responses.GetPageTextStructuredRect{p}})
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		slices.SortStableFunc(r.pieces, func(a, b *responses.GetPageTextStructuredRect) int {
			return cmp.Compare(a.PointPosition.Left, b.PointPosition.Left)
		})
		var line strings.Builder
		for i, p := range r.pieces {
			if i > 0 {
				gap := p.PointPosition.Left - r.pieces[i-1].PointPosition.Right
				switch {
				case gap > r.height*columnGap:
					line.WriteByte('\t')
				case gap > r.height*0.1:
					line.WriteByte(' ')
				}
			}
			line.WriteString(strings.Join(strings.Fields(p.Text), " "))
		}
		text := line.String()
		out = append(out, strings.ToValidUTF8(text[:min(len(text), maxRowLength)], ""))
	}
	return out
}
