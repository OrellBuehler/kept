package reports

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
)

// A4, in points.
const (
	pageWidth  = 595.28
	pageHeight = 841.89
)

// document writes a PDF page by page: text and straight lines, measured from
// the top left corner.
type document struct {
	// pages are the compressed content streams.
	pages   [][]byte
	content bytes.Buffer
	used    [faces]map[uint16]rune
	zip     *zlib.Writer
}

// deflate reuses one compressor: a new one costs more memory than a page.
func (d *document) deflate(data []byte) []byte {
	var out bytes.Buffer
	if d.zip == nil {
		d.zip = zlib.NewWriter(&out)
	} else {
		d.zip.Reset(&out)
	}
	// Writing to a buffer cannot fail.
	_, _ = d.zip.Write(data)
	_ = d.zip.Close()
	return out.Bytes()
}

// text draws one line whose baseline is at y.
func (d *document) text(x, y float64, text string, face int, size float64, color string) {
	d.write(&d.content, x, y, text, face, size, color)
}

func (d *document) write(out *bytes.Buffer, x, y float64, text string, face int, size float64, color string) {
	if text == "" {
		return
	}
	f := fonts()[face]
	if d.used[face] == nil {
		d.used[face] = map[uint16]rune{}
	}
	fmt.Fprintf(out, "BT /F%d %g Tf %s rg %.3f %.3f Td <", face+1, size, color, x, pageHeight-y)
	for _, r := range text {
		glyph := f.glyphs[r]
		if _, ok := d.used[face][glyph]; !ok {
			d.used[face][glyph] = r
		}
		fmt.Fprintf(out, "%04X", glyph)
	}
	out.WriteString("> Tj ET\n")
}

// rule draws a horizontal line centred on y.
func (d *document) rule(x, y, length, thickness float64, color string) {
	fmt.Fprintf(&d.content, "%s RG %g w %.3f %.3f m %.3f %.3f l S\n",
		color, thickness, x, pageHeight-y, x+length, pageHeight-y)
}

func (d *document) endPage() {
	d.pages = append(d.pages, d.deflate(d.content.Bytes()))
	d.content.Reset()
}

// pdfString is a text string of the document information.
func pdfString(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r < 32 || r > 126 }) {
		return "(" + strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(s) + ")"
	}
	var out strings.Builder
	out.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&out, "%04X", u)
	}
	return out.String() + ">"
}

// toUnicode maps the glyphs of a face back to characters, so that text can be
// selected, searched and extracted.
func toUnicode(used map[uint16]rune, glyphs []uint16) []byte {
	var out strings.Builder
	out.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n" +
		"/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	for chunk := range slices.Chunk(glyphs, 100) {
		fmt.Fprintf(&out, "%d beginbfchar\n", len(chunk))
		for _, g := range chunk {
			fmt.Fprintf(&out, "<%04X> <", g)
			for _, u := range utf16.Encode([]rune{used[g]}) {
				fmt.Fprintf(&out, "%04X", u)
			}
			out.WriteString(">\n")
		}
		out.WriteString("endbfchar\n")
	}
	out.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	return []byte(out.String())
}

// finish writes the file. footers are drawn last, when the number of pages is
// known. date (YYYY-MM-DD) is the creation date, so that the same input gives
// the same bytes.
func (d *document) finish(title, date string, footer func(out *bytes.Buffer, page, pages int)) []byte {
	footers := make([][]byte, len(d.pages))
	for i := range d.pages {
		var out bytes.Buffer
		footer(&out, i+1, len(d.pages))
		footers[i] = d.deflate(out.Bytes())
	}

	var out bytes.Buffer
	var offsets []int
	out.WriteString("%PDF-1.7\n%\xff\xff\xff\xff\n")
	object := func(body string, stream []byte) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n", len(offsets))
		if stream == nil {
			out.WriteString("<< " + body + " >>")
		} else {
			fmt.Fprintf(&out, "<< %s /Filter /FlateDecode /Length %d >>\nstream\n", body, len(stream))
			out.Write(stream)
			out.WriteString("\nendstream")
		}
		out.WriteString("\nendobj\n")
	}

	// Objects 1 to 3, then five per used face, then three per page.
	var used []int
	for face := range faces {
		if len(d.used[face]) > 0 {
			used = append(used, face)
		}
	}
	firstPage := 4 + 5*len(used)
	object("/Type /Catalog /Pages 2 0 R", nil)
	kids := make([]string, len(d.pages))
	for i := range d.pages {
		kids[i] = fmt.Sprintf("%d 0 R", firstPage+3*i)
	}
	object(fmt.Sprintf("/Type /Pages /Count %d /Kids [%s]", len(d.pages), strings.Join(kids, " ")), nil)
	object(fmt.Sprintf("/Title %s /Author (Kept) /Creator (Kept) /Producer (Kept) /CreationDate (D:%s000000Z)",
		pdfString(title), strings.ReplaceAll(date, "-", "")), nil)

	resources := ""
	for _, face := range used {
		f, glyphSet := fonts()[face], d.used[face]
		glyphs := make([]uint16, 0, len(glyphSet))
		for g := range glyphSet {
			glyphs = append(glyphs, g)
		}
		slices.Sort(glyphs)
		scale := func(v float64) int { return int(v * 1000 / f.unitsPerEm) }
		var widths strings.Builder
		for _, g := range glyphs {
			fmt.Fprintf(&widths, "%d [%g] ", g, float64(f.advances[g])*1000/f.unitsPerEm)
		}
		file := f.subset(glyphSet)
		// The tag marks a subset.
		name := fmt.Sprintf("KEPTA%c+%s", 'A'+face, f.name)
		id := len(offsets) + 1
		resources += fmt.Sprintf("/F%d %d 0 R ", face+1, id)
		object(fmt.Sprintf("/Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R",
			name, id+1, id+4), nil)
		object(fmt.Sprintf("/Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> "+
			"/FontDescriptor %d 0 R /CIDToGIDMap /Identity /W [%s]", name, id+2, widths.String()), nil)
		object(fmt.Sprintf("/Type /FontDescriptor /FontName /%s /Flags 4 /FontBBox [%d %d %d %d] /ItalicAngle %d /Ascent %d /Descent %d /CapHeight %d /StemV 80 /FontFile2 %d 0 R",
			name, scale(f.box[0]), scale(f.box[1]), scale(f.box[2]), scale(f.box[3]), f.italicAngle,
			scale(f.ascender), scale(f.descender), scale(f.capHeight), id+3), nil)
		object(fmt.Sprintf("/Length1 %d", len(file)), d.deflate(file))
		object("", d.deflate(toUnicode(glyphSet, glyphs)))
	}

	for i, page := range d.pages {
		id := len(offsets) + 1
		object(fmt.Sprintf("/Type /Page /Parent 2 0 R /MediaBox [0 0 %g %g] /Resources << /Font << %s>> >> /Contents [%d 0 R %d 0 R]",
			pageWidth, pageHeight, resources, id+1, id+2), nil)
		object("", page)
		object("", footers[i])
	}

	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info 3 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return out.Bytes()
}
