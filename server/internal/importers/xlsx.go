package importers

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/OrellBuehler/kept/server/internal/js"
)

const (
	maxXlsxFileBytes     = 25 * 1024 * 1024
	maxXlsxXMLBytes      = 25 * 1024 * 1024
	maxCompressionRatio  = 100
	ratioCheckFromBytes  = 100_000
	maxExponent          = 40
	maxXlsxRows          = 200_000
	maxXlsxColumns       = 512
	xlsxCorrupt          = "XLSX archive is corrupt"
	maxDeflateExpansion  = 1032
	utf8NameFlag         = 0x800
	maxSpreadsheetSerial = 2_958_466
)

var xlsxOptions = xmlOptions{entities: true, lists: []string{"row", "c", "si", "r", "sheet", "Relationship", "xf", "numFmt"}}

func asRec(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// cellText is the text of a <t> element, which may carry attributes (xml:space)
// and thus be a map.
func cellText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var b strings.Builder
		for _, e := range x {
			b.WriteString(cellText(e))
		}
		return b.String()
	}
	s, _ := asRec(v)["#text"].(string)
	return s
}

// stringItemText reads plain or rich text (runs <r><t>); phonetic hints are ignored.
func stringItemText(si any) string {
	m := asRec(si)
	if r, ok := m["r"]; ok {
		var b strings.Builder
		for _, run := range asArray(r) {
			b.WriteString(cellText(asRec(run)["t"]))
		}
		return b.String()
	}
	return cellText(m["t"])
}

var escapedRun = regexp.MustCompile(`(?:_x[0-9A-Fa-f]{4}_)+`)

// unescapeXlsxText resolves _xHHHH_, which holds UTF-16 units.
func unescapeXlsxText(s string) string {
	return escapedRun.ReplaceAllStringFunc(s, func(run string) string {
		var units []uint16
		for i := 0; i < len(run); i += 7 {
			n, _ := strconv.ParseUint(run[i+2:i+6], 16, 16)
			units = append(units, uint16(n))
		}
		return string(utf16.Decode(units))
	})
}

func parseXlsxPart(content []byte, what string) map[string]any {
	tree, err := parseXMLTree(DecodeUTF8(content), xlsxOptions)
	if err != nil {
		fail("XLSX " + what + " is not well-formed XML")
	}
	return tree
}

var builtinDateFormats = []int{14, 15, 16, 17, 18, 19, 20, 21, 22, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36,
	45, 46, 47, 50, 51, 52, 53, 54, 55, 56, 57, 58}

var formatNoise = []*regexp.Regexp{
	regexp.MustCompile(`"[^"]*"`),
	regexp.MustCompile(`\[[^\]]*\]`),
	regexp.MustCompile(`\\[^\n\r\x{2028}\x{2029}]`),
	regexp.MustCompile(`_[^\n\r\x{2028}\x{2029}]`),
	regexp.MustCompile(`\*[^\n\r\x{2028}\x{2029}]`),
}

func isDateFormatCode(code string) bool {
	for _, re := range formatNoise {
		code = re.ReplaceAllString(code, "")
	}
	if strings.EqualFold(js.Trim(code), "general") {
		return false
	}
	return strings.ContainsAny(code, "dmyhsDMYHS")
}

var (
	exponentNumber = regexp.MustCompile(`^([+-]?)(\d*)\.?(\d*)[eE]([+-]?\d+)$`)
	trailingZeros  = regexp.MustCompile(`\.?0+$`)
)

// NumberToPlainString renders a stored number as a plain decimal string without
// changing its value: exponent notation is expanded exactly. Nothing is rounded,
// so a float artefact such as 0.30000000000000004 stays visible and is refused
// by the amount parser instead of being silently altered.
func NumberToPlainString(raw string) (string, error) {
	s := js.Trim(raw)
	m := exponentNumber.FindStringSubmatch(s)
	if m == nil {
		return strings.TrimPrefix(s, "+"), nil
	}
	sign, whole, fraction := m[1], m[2], m[3]
	exp, err := strconv.Atoi(m[4])
	if err != nil || exp > maxExponent || exp < -maxExponent {
		return "", &FormatError{Message: "XLSX contains a number with a huge exponent"}
	}
	digits := whole + fraction
	point := len(whole) + exp
	var out string
	switch {
	case point <= 0:
		out = "0." + strings.Repeat("0", -point) + digits
	case point >= len(digits):
		out = digits + strings.Repeat("0", point-len(digits))
	default:
		out = digits[:point] + "." + digits[point:]
	}
	for len(out) > 1 && out[0] == '0' && out[1] >= '0' && out[1] <= '9' {
		out = out[1:]
	}
	if strings.Contains(out, ".") {
		out = trailingZeros.ReplaceAllString(out, "")
	}
	if sign == "-" && strings.ContainsAny(out, "123456789") {
		out = "-" + out
	}
	return out, nil
}

var (
	radixNumber = regexp.MustCompile(`^0([xX][0-9a-fA-F]+|[oO][0-7]+|[bB][01]+)$`)
	floatNumber = regexp.MustCompile(`^[+-]?(Infinity|(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?)$`)
)

// jsNumber is Number(s): NaN when the text is not a number.
func jsNumber(s string) float64 {
	s = js.Trim(s)
	switch {
	case s == "":
		return 0
	case radixNumber.MatchString(s):
		n, err := strconv.ParseUint(s, 0, 64)
		if err != nil {
			return math.Inf(1)
		}
		return float64(n)
	case floatNumber.MatchString(s):
		f, _ := strconv.ParseFloat(s, 64)
		return f
	}
	return math.NaN()
}

func attrNumber(v any, fallback float64) float64 {
	if s, ok := v.(string); ok {
		return jsNumber(s)
	}
	return fallback
}

func serialToIsoDate(serial float64, date1904 bool) string {
	if serial < 0 || serial >= maxSpreadsheetSerial {
		fail("XLSX contains an out-of-range date value")
	}
	whole := int(serial)
	// The 1900 system treats 1900 as a leap year; serials >= 61 map from 1899-12-30.
	epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if date1904 {
		epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	} else if whole < 60 {
		epoch = time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC)
	}
	d := epoch.AddDate(0, 0, whole)
	if d.Year() > 9999 {
		return fmt.Sprintf("+%06d-%02d", d.Year(), d.Month())
	}
	return d.Format(time.DateOnly)
}

var cellLetters = regexp.MustCompile(`^[A-Za-z]+`)

func columnIndex(ref string) int {
	letters := cellLetters.FindString(ref)
	if letters == "" {
		fail(`Invalid cell reference "` + ref + `"`)
	}
	n := 0
	for i := 0; i < len(letters); i++ {
		n = min(n*26+int(letters[i]|0x20)-'a'+1, 1<<30)
	}
	return n - 1
}

type zipEntry struct {
	name             string
	file             *zip.File
	offset           int64
	compressed, size uint64
}

// openZip lists the entries, refusing an archive whose sizes cannot be true.
func openZip(b []byte) []zipEntry {
	r, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		fail(xlsxCorrupt)
	}
	entries := make([]zipEntry, len(r.File))
	for i, f := range r.File {
		offset, err := f.DataOffset()
		if err != nil || uint64(offset)+f.CompressedSize64 > uint64(len(b)) ||
			f.Method == zip.Deflate && f.UncompressedSize64 > f.CompressedSize64*maxDeflateExpansion {
			fail(xlsxCorrupt)
		}
		name := f.Name
		if f.Flags&utf8NameFlag == 0 {
			latin, _ := DecodeText([]byte(name), "iso-8859-1")
			name = latin
		}
		entries[i] = zipEntry{name, f, offset, f.CompressedSize64, f.UncompressedSize64}
	}
	return entries
}

// unzipEntries inflates the picked entries within the limits against zip bombs.
func unzipEntries(b []byte, entries []zipEntry, pick func(string) bool) map[string][]byte {
	total := uint64(0)
	out := map[string][]byte{}
	for _, e := range entries {
		if !pick(e.name) {
			continue
		}
		if e.size > maxXlsxXMLBytes {
			fail("XLSX part " + e.name + " is too large when uncompressed")
		}
		if e.size > ratioCheckFromBytes && e.size > e.compressed*maxCompressionRatio {
			fail("XLSX part " + e.name + " has a suspicious compression ratio")
		}
		if total += e.size; total > maxXlsxXMLBytes {
			fail("XLSX is too large when uncompressed")
		}
		data := b[e.offset : e.offset+int64(e.compressed)]
		switch e.file.Method {
		case zip.Store:
			out[e.name] = data
		case zip.Deflate:
			r := flate.NewReader(bytes.NewReader(data))
			content, err := io.ReadAll(io.LimitReader(r, int64(e.size)))
			// What exceeds the announced size is dropped, but the stream must still end properly.
			if err == nil {
				_, err = io.Copy(io.Discard, io.LimitReader(r, maxXlsxXMLBytes))
			}
			if err != nil {
				fail(xlsxCorrupt)
			}
			out[e.name] = content
		default:
			fail(xlsxCorrupt)
		}
	}
	return out
}

type XlsxOptions struct {
	// Decimal separator used when rendering numeric cells; match the mapping profile.
	DecimalSeparator string `json:"decimalSeparator"`
}

var worksheetName = regexp.MustCompile(`^xl/worksheets/[^/]+\.xml$`)

// ReadXlsx reads the first sheet of an .xlsx workbook into rows of strings. Date
// cells become YYYY-MM-DD, numeric cells exact decimal strings, text cells are
// returned verbatim. The input is bounded against zip bombs and sparse sheets.
func ReadXlsx(b []byte, options XlsxOptions) (rows [][]string, err error) {
	defer catch(&err)
	if len(b) > maxXlsxFileBytes {
		fail("XLSX file is too large")
	}
	magic := binary.LittleEndian.Uint16(append(slices.Clip(b[:min(len(b), 2)]), 0, 0))
	if magic == 0xcfd0 {
		fail("File is a legacy .xls or encrypted workbook; save it as .xlsx or CSV")
	}
	if magic != 0x4b50 {
		fail("File is not an XLSX workbook (not a zip archive)")
	}

	entries := openZip(b)
	names := map[string]bool{}
	var sheets []string
	for _, e := range entries {
		if !names[e.name] && worksheetName.MatchString(e.name) {
			sheets = append(sheets, e.name)
		}
		names[e.name] = true
	}
	slices.Sort(sheets)
	if !names["xl/workbook.xml"] || len(sheets) == 0 {
		fail("XLSX workbook has no worksheet")
	}
	only := func(wanted ...string) map[string][]byte {
		return unzipEntries(b, entries, func(n string) bool { return slices.Contains(wanted, n) })
	}

	workbook := parseXlsxPart(only("xl/workbook.xml")["xl/workbook.xml"], "workbook")
	root := asRec(workbook["workbook"])
	d1904, _ := asRec(root["workbookPr"])["@_date1904"].(string)
	date1904 := d1904 == "1" || d1904 == "true"
	var firstSheet any
	if list := asArray(asRec(root["sheets"])["sheet"]); len(list) > 0 {
		firstSheet = list[0]
	}

	sheetPath := sheets[0]
	const relsPath = "xl/_rels/workbook.xml.rels"
	if relID, ok := asRec(firstSheet)["@_id"].(string); ok && names[relsPath] {
		rels := parseXlsxPart(only(relsPath)[relsPath], "relationships")
		for _, r := range asArray(asRec(rels["Relationships"])["Relationship"]) {
			if id, _ := asRec(r)["@_Id"].(string); id != relID {
				continue
			}
			if target, ok := asRec(r)["@_Target"].(string); ok {
				path, absolute := strings.CutPrefix(target, "/")
				if !absolute {
					path = "xl/" + strings.TrimPrefix(target, "./")
				}
				if names[path] {
					sheetPath = path
				}
			}
			break
		}
	}

	files := only(sheetPath, "xl/styles.xml", "xl/sharedStrings.xml")

	var shared []string
	if content, ok := files["xl/sharedStrings.xml"]; ok {
		sst := asRec(parseXlsxPart(content, "shared strings")["sst"])
		for _, si := range asArray(sst["si"]) {
			shared = append(shared, unescapeXlsxText(stringItemText(si)))
		}
	}

	dateStyles := map[float64]bool{}
	if content, ok := files["xl/styles.xml"]; ok {
		styles := asRec(parseXlsxPart(content, "styles")["styleSheet"])
		custom := map[float64]string{}
		for _, nf := range asArray(asRec(styles["numFmts"])["numFmt"]) {
			m := asRec(nf)
			code, _ := m["@_formatCode"].(string)
			custom[attrNumber(m["@_numFmtId"], math.NaN())] = code
		}
		for i, xf := range asArray(asRec(styles["cellXfs"])["xf"]) {
			id := attrNumber(asRec(xf)["@_numFmtId"], 0)
			code, isCustom := custom[id]
			date := isCustom && isDateFormatCode(code)
			if !isCustom {
				date = id == math.Trunc(id) && slices.Contains(builtinDateFormats, int(id))
			}
			if date {
				dateStyles[float64(i)] = true
			}
		}
	}

	sheetText := DecodeUTF8(files[sheetPath])
	checkSheetShape(sheetText)
	sheet := asRec(parseXlsxPart([]byte(sheetText), "worksheet")["worksheet"])
	rows = [][]string{}
	book := xlsxBook{shared, dateStyles, date1904, options.DecimalSeparator == ","}

	next := 0
	for _, rowNode := range asArray(asRec(sheet["sheetData"])["row"]) {
		row := asRec(rowNode)
		index := float64(next)
		if declared, ok := row["@_r"].(string); ok {
			index = jsNumber(declared) - 1
		}
		if index != math.Trunc(index) || math.IsInf(index, 0) || index < float64(next) {
			fail("XLSX worksheet has out-of-order rows")
		}
		if index >= maxXlsxRows {
			fail(fmt.Sprintf("XLSX worksheet exceeds %d rows", maxXlsxRows))
		}
		for len(rows) < int(index) {
			rows = append(rows, []string{})
		}
		cells := []string{}
		nextCol := 0
		for _, cellNode := range asArray(row["c"]) {
			cell := asRec(cellNode)
			col := nextCol
			if ref, ok := cell["@_r"].(string); ok {
				col = columnIndex(ref)
			}
			if col >= maxXlsxColumns {
				fail(fmt.Sprintf("XLSX worksheet exceeds %d columns", maxXlsxColumns))
			}
			nextCol = col + 1
			for len(cells) <= col {
				cells = append(cells, "")
			}
			cells[col] = book.value(cell)
		}
		rows = append(rows, cells)
		next = int(index) + 1
	}
	return rows, nil
}

type xlsxBook struct {
	shared     []string
	dateStyles map[float64]bool
	date1904   bool
	comma      bool
}

func (b xlsxBook) value(cell map[string]any) string {
	kind, _ := cell["@_t"].(string)
	raw := cellText(cell["v"])
	switch kind {
	case "inlineStr":
		return unescapeXlsxText(stringItemText(cell["is"]))
	case "s":
		n := jsNumber(raw)
		if n != math.Trunc(n) || n < 0 || n >= float64(len(b.shared)) {
			fail("XLSX references missing shared string " + raw)
		}
		return b.shared[int(n)]
	case "str", "e":
		return unescapeXlsxText(raw)
	case "b":
		if raw == "1" {
			return "TRUE"
		}
		return "FALSE"
	case "d":
		return js.Head(raw, 10)
	}
	if js.Trim(raw) == "" {
		return ""
	}
	if n := jsNumber(raw); b.dateStyles[attrNumber(cell["@_s"], 0)] && !math.IsNaN(n) && !math.IsInf(n, 0) {
		return serialToIsoDate(n, b.date1904)
	}
	plain, err := NumberToPlainString(raw)
	if err != nil {
		fail(err.Error())
	}
	if b.comma {
		return strings.Replace(plain, ".", ",", 1)
	}
	return plain
}

var (
	rowTag  = regexp.MustCompile(`<(?:\w+:)?row[` + jsSpace + `>/]`)
	cellTag = regexp.MustCompile(`<(?:\w+:)?c[` + jsSpace + `>/]`)
)

// checkSheetShape counts elements cheaply before the XML is parsed.
func checkSheetShape(xml string) {
	count := func(re *regexp.Regexp, limit int) bool {
		n := 0
		for at := 0; n <= limit; n++ {
			m := re.FindStringIndex(xml[at:])
			if m == nil {
				break
			}
			at += m[1]
		}
		return n > limit
	}
	if count(rowTag, maxXlsxRows) {
		fail(fmt.Sprintf("XLSX worksheet exceeds %d rows", maxXlsxRows))
	}
	// A cell takes at least 3 bytes, so a shorter sheet cannot hold too many.
	if len(xml) > maxXlsxRows*maxXlsxColumns*3 && count(cellTag, maxXlsxRows*maxXlsxColumns) {
		fail("XLSX worksheet has too many cells")
	}
}
