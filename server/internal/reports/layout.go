package reports

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// The page's margins and the space between a table's edge and its text.
const (
	marginLeft   = 40.0
	marginTop    = 40.0
	marginBottom = 50.0
	contentWidth = pageWidth - 2*marginLeft
	cellPadding  = 4.0
	minFill      = 60.0
	ruleWidth    = 0.5
)

// Column widths: a positive number is fixed.
const (
	auto = 0.0  // as wide as its content
	fill = -1.0 // a share of what is left
)

const (
	black = "0 0 0"
	muted = "0.322 0.322 0.357" // #52525b
	grid  = "0.831 0.831 0.847" // #d4d4d8
	red   = "0.725 0.11 0.11"   // #b91c1c
	green = "0.082 0.502 0.239" // #15803d
)

// para is a run of text in one style that wraps within its place.
type para struct {
	text string
	face int
	// size and color default to the table's size and black.
	size   float64
	color  string
	noWrap bool
}

type cell struct {
	paras []para
	right bool
}

func one(p para) cell             { return cell{paras: []para{p}} }
func stack(p ...para) cell        { return cell{paras: p} }
func (c cell) rightAligned() cell { c.right = true; return c }
func amount(p para) cell          { p.noWrap = true; return cell{paras: []para{p}, right: true} }

type table struct {
	widths []float64
	// rows begin with the header when there is one; it repeats on every page.
	rows   [][]cell
	header bool
	// plain tables have no rules and less room around their rows.
	plain bool
	size  float64
}

type layout struct {
	doc document
	y   float64
}

const bottom = pageHeight - marginBottom

func (l *layout) newPage() {
	l.doc.endPage()
	l.y = marginTop
}

type line struct {
	text           string
	face           int
	size           float64
	color          string
	height, ascent float64
}

func clean(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
}

// words splits where a line may break: after spaces, and after a hyphen or
// slash that joins words. Dates and amounts stay whole.
func words(text string) []string {
	var out []string
	runes := []rune(text)
	start := 0
	for i := 0; i+1 < len(runes); i++ {
		r, next := runes[i], runes[i+1]
		if r == ' ' && next != ' ' || (r == '-' || r == '/') && unicode.IsLetter(next) && i > start {
			out = append(out, string(runes[start:i+1]))
			start = i + 1
		}
	}
	return append(out, string(runes[start:]))
}

func trimmed(s string) string { return strings.TrimRight(s, " ") }

// wrap breaks a text into lines of at most width; a word that alone is wider
// is cut.
func wrap(text string, f *font, size, width float64) []string {
	var out []string
	for _, hard := range strings.Split(text, "\n") {
		current := ""
		for _, word := range words(hard) {
			if f.width(trimmed(current+word), size) <= width {
				current += word
				continue
			}
			if current != "" {
				out = append(out, trimmed(current))
				current = ""
			}
			for _, r := range word {
				if current != "" && r != ' ' && f.width(current+string(r), size) > width {
					out = append(out, current)
					current = ""
				}
				current += string(r)
			}
		}
		out = append(out, trimmed(current))
	}
	return out
}

func (p para) styled(size float64) para {
	if p.size == 0 {
		p.size = size
	}
	if p.color == "" {
		p.color = black
	}
	p.text = clean(p.text)
	return p
}

func (p para) lines(width float64) []line {
	f := fonts()[p.face]
	var texts []string
	if p.noWrap {
		texts = strings.Split(p.text, "\n")
	} else {
		texts = wrap(p.text, f, p.size, width)
	}
	out := make([]line, len(texts))
	for i, t := range texts {
		out[i] = line{t, p.face, p.size, p.color, f.lineHeight(p.size), f.ascender * p.size / f.unitsPerEm}
	}
	return out
}

// paragraph writes text across the page with space above and below.
func (l *layout) paragraph(p para, above, below float64) {
	l.y += above
	for _, ln := range p.styled(10).lines(contentWidth) {
		if l.y+ln.height > bottom {
			l.newPage()
		}
		l.doc.text(marginLeft, l.y+ln.ascent, ln.text, ln.face, ln.size, ln.color)
		l.y += ln.height
	}
	l.y += below
}

func (l *layout) heading(title, subtitle string) {
	l.paragraph(para{text: title, face: bold, size: 18}, 0, 0)
	if subtitle != "" {
		l.paragraph(para{text: subtitle, color: muted}, 2, 0)
	}
}

func (l *layout) section(title string) {
	l.paragraph(para{text: title, face: bold, size: 12}, 16, 6)
}

func (t table) padding(column int) (left, right float64) {
	left, right = cellPadding, cellPadding
	if t.plain {
		if column == 0 {
			left = 0
		}
		if column == len(t.widths)-1 {
			right = 0
		}
	}
	return left, right
}

// columns resolves the widths: content-sized columns get what they ask for
// while there is room, else a share between their narrowest and widest form,
// and filling columns divide the rest.
func (t table) columns() []float64 {
	n := len(t.widths)
	narrow, wide := make([]float64, n), make([]float64, n)
	for _, row := range t.rows {
		for i, c := range row {
			for _, p := range c.paras {
				p = p.styled(t.size)
				f := fonts()[p.face]
				for _, hard := range strings.Split(p.text, "\n") {
					whole := f.width(trimmed(hard), p.size)
					wide[i] = max(wide[i], whole)
					if p.noWrap {
						narrow[i] = max(narrow[i], whole)
						continue
					}
					for _, word := range words(hard) {
						narrow[i] = max(narrow[i], f.width(trimmed(word), p.size))
					}
				}
			}
		}
	}
	available := contentWidth
	out := make([]float64, n)
	var autoNarrow, autoWide, fillNarrow, fillWide float64
	fills := 0.0
	for i, w := range t.widths {
		left, right := t.padding(i)
		available -= left + right
		switch w {
		case auto:
			autoNarrow += narrow[i]
			autoWide += wide[i]
		case fill:
			fills++
			fillNarrow, fillWide = max(fillNarrow, narrow[i]), max(fillWide, wide[i])
		default:
			out[i] = w
			available -= w
		}
	}
	least, most := autoNarrow+fillNarrow*fills, autoWide+fillWide*fills
	// How far between the narrowest and the widest form the columns are.
	share := 0.0
	switch {
	case least >= available:
	case most < available:
		share = 1
	default:
		share = (available - least) / (most - least)
	}
	rest := available
	for i, w := range t.widths {
		if w == auto {
			out[i] = narrow[i] + (wide[i]-narrow[i])*share
			rest -= out[i]
		}
	}
	for i, w := range t.widths {
		if w != fill {
			continue
		}
		switch {
		case least >= available:
			// A word too wide for the page is cut, rather than pushing the
			// columns after it off the paper.
			out[i] = min(fillNarrow, max(rest/fills, minFill))
		case most < available:
			out[i] = rest / fills
		default:
			out[i] = fillNarrow + (fillWide-fillNarrow)*share
		}
	}
	return out
}

// row is the lines of each cell of a table row.
func (t table) row(cells []cell, widths []float64) [][]line {
	out := make([][]line, len(cells))
	for i, c := range cells {
		for _, p := range c.paras {
			out[i] = append(out[i], p.styled(t.size).lines(widths[i])...)
		}
	}
	return out
}

func height(columns [][]line) (first, all float64) {
	for _, lines := range columns {
		sum := 0.0
		for i, ln := range lines {
			if i == 0 {
				first = max(first, ln.height)
			}
			sum += ln.height
		}
		all = max(all, sum)
	}
	return first, all
}

// table draws a table. A row that does not fit continues on the next page,
// under the header again.
func (l *layout) table(t table) {
	if t.size == 0 {
		t.size = 10
	}
	widths := t.columns()
	pad := cellPadding
	if t.plain {
		pad = 2
	}
	total := 0.0
	for i, w := range widths {
		left, right := t.padding(i)
		total += left + w + right
	}
	var header [][]line
	if t.header {
		header = t.row(t.rows[0], widths)
	}

	draw := func(cells []cell, columns [][]line, repeat bool) {
		columns = slices.Clone(columns)
		for {
			l.y += pad
			end, more := l.y, false
			x := marginLeft
			for i, lines := range columns {
				left, right := t.padding(i)
				x += left
				y := l.y
				for len(lines) > 0 && y+lines[0].height <= bottom {
					ln := lines[0]
					at := x
					if cells[i].right {
						at += widths[i] - fonts()[ln.face].width(ln.text, ln.size)
					}
					l.doc.text(at, y+ln.ascent, ln.text, ln.face, ln.size, ln.color)
					y += ln.height
					lines = lines[1:]
				}
				columns[i] = lines
				end, more = max(end, y), more || len(lines) > 0
				x += widths[i] + right
			}
			if !more {
				l.y = end + pad
				return
			}
			l.newPage()
			if repeat {
				l.drawHeader(t, header, widths, pad, total)
			}
		}
	}

	for i, cells := range t.rows {
		columns := header
		if i > 0 || !t.header {
			columns = t.row(cells, widths)
		}
		// The header does not stay behind alone at the foot of a page.
		if i == 0 && t.header && len(t.rows) > 1 {
			_, headerHeight := height(columns)
			first, _ := height(t.row(t.rows[1], widths))
			if l.y+headerHeight+first+4*pad+ruleWidth > bottom {
				l.newPage()
			}
		}
		draw(cells, columns, t.header && i > 0)
		if i < len(t.rows)-1 && !t.plain {
			l.rule(total)
		}
	}
}

func (l *layout) rule(width float64) {
	l.doc.rule(marginLeft, l.y+ruleWidth/2, width, ruleWidth, grid)
	l.y += ruleWidth
}

func (l *layout) drawHeader(t table, header [][]line, widths []float64, pad, total float64) {
	l.y += pad
	x, end := marginLeft, l.y
	for i, lines := range header {
		left, right := t.padding(i)
		x += left
		y := l.y
		for _, ln := range lines {
			at := x
			if t.rows[0][i].right {
				at += widths[i] - fonts()[ln.face].width(ln.text, ln.size)
			}
			l.doc.text(at, y+ln.ascent, ln.text, ln.face, ln.size, ln.color)
			y += ln.height
		}
		end = max(end, y)
		x += widths[i] + right
	}
	l.y = end + pad
	l.rule(total)
}

// render lays out a report. generatedOn (YYYY-MM-DD) stands in every footer
// and replaces the wall clock in the file.
func render(title, generatedOn string, content func(l *layout)) []byte {
	l := &layout{y: marginTop}
	content(l)
	l.doc.endPage()
	return l.doc.finish(title, generatedOn, func(out *bytes.Buffer, page, pages int) {
		f := fonts()[regular]
		const size = 8.0
		y := pageHeight - marginBottom + 16 + f.ascender*size/f.unitsPerEm
		l.doc.write(out, marginLeft, y, "Generated "+generatedOn, regular, size, muted)
		number := fmt.Sprintf("Page %d of %d", page, pages)
		l.doc.write(out, pageWidth-marginLeft-f.width(number, size), y, number, regular, size, muted)
	})
}
