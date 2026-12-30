package pdfread

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	pdfiumerrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"

	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/qrbill"
)

type pass struct {
	dpi       float64
	maxPixels float64
	hard      bool
}

// First pass: plain decode of a 300 dpi render, then harder decodes of cheaper
// renders: a poor scan is often only readable at one of the resolutions.
var passes = []pass{{300, 12_000_000, false}, {200, 4_000_000, true}, {150, 2_300_000, true}}

type engine struct {
	pdf          pdfium.Pdfium
	zxing        *reader
	doc          references.FPDF_DOCUMENT
	deadline     time.Time
	moreDeadline time.Time
	log          []string
}

func (e *engine) logf(format string, args ...any) {
	e.log = append(e.log, fmt.Sprintf(format, args...))
}

func overdue(deadline time.Time) bool { return time.Now().After(deadline) }

func pageOrder(pages int) []int {
	var order []int
	for p := pages; p >= 1 && len(order) < maxRenderedPages; p-- {
		order = append(order, p)
	}
	return order
}

func (e *engine) page(number int) requests.Page {
	return requests.Page{ByIndex: &requests.PageByIndex{Document: e.doc, Index: number - 1}}
}

// decodePage gives the SPC codes of a page and the pass that read them.
func (e *engine) decodePage(number int, deadline time.Time, todo []pass) (codes []code, by *pass, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = errors.New("panic while decoding")
		}
	}()
	size, err := e.pdf.GetPageSize(&requests.GetPageSize{Page: e.page(number)})
	if err != nil {
		return nil, nil, err
	}
	for i := range todo {
		if overdue(deadline) {
			return nil, nil, errTooSlow
		}
		p := todo[i]
		scale := math.Min(p.dpi/72, math.Sqrt(p.maxPixels/(size.Width*size.Height)))
		width, height := math.Ceil(size.Width*scale), math.Ceil(size.Height*scale)
		if !(width >= 1 && height >= 1 && width*height <= 2*p.maxPixels) {
			return nil, nil, errors.New("page size out of range")
		}
		rendered, err := e.pdf.RenderPageInPixels(&requests.RenderPageInPixels{
			Page: e.page(number), Width: int(width), Height: int(height),
			RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT,
			ImageFormat: requests.RenderImageFormatGrayscale,
		})
		if err != nil {
			return nil, nil, err
		}
		picture := tight(rendered.Result.RenderedImage)
		rendered.Cleanup()
		if overdue(deadline) {
			return nil, nil, errTooSlow
		}
		found, err := e.zxing.decode(picture, p.hard)
		if err != nil {
			return nil, nil, err
		}
		if len(found) > 0 {
			return found, &todo[i], nil
		}
	}
	return nil, nil, nil
}

// tight copies the render out of PDFium's memory, without row padding.
func tight(src any) *image.Gray {
	g := src.(*image.Gray)
	w, h := g.Rect.Dx(), g.Rect.Dy()
	out := image.NewGray(image.Rect(0, 0, w, h))
	for y := range h {
		copy(out.Pix[y*w:(y+1)*w], g.Pix[y*g.Stride:])
	}
	return out
}

type foundSlip struct {
	code
	page int
	qr   *qrbill.Bill
}

func inReadingOrder(a, b foundSlip) int {
	if a.page != b.page {
		return a.page - b.page
	}
	if math.Abs(a.top-b.top) > sameRowPx {
		return int(math.Copysign(1, a.top-b.top))
	}
	return int(math.Copysign(1, a.left-b.left))
}

// readText joins the page texts by newlines, stopping once there is enough.
func (e *engine) readText(pages int) (string, error) {
	var b strings.Builder
	units := 0
	for p := 1; p <= pages && units < maxTextChars; p++ {
		t, err := e.pdf.GetPageText(&requests.GetPageText{Page: e.page(p)})
		if err != nil {
			return "", err
		}
		text := strings.ReplaceAll(t.Text, "\r\n", "\n")
		if p > 1 {
			b.WriteByte('\n')
			units++
		}
		b.WriteString(text)
		units += js.Len(text)
	}
	return js.Head(b.String(), maxTextChars), nil
}

// FieldsFromQR are the bill fields a payment slip fills.
func FieldsFromQR(qr *qrbill.Bill) BillFields {
	return BillFields{
		CreditorName:  &qr.Creditor.Name,
		CreditorIBAN:  &qr.CreditorIBAN,
		Amount:        qr.Amount,
		Currency:      &qr.Currency,
		Reference:     qr.Reference,
		ReferenceType: &qr.ReferenceType,
		DueDate:       qr.DueDate,
		InvoiceNumber: qr.InvoiceNumber,
	}
}

// load opens the document and gives its number of pages.
func (e *engine) load(data []byte) (int, error) {
	opened, err := e.pdf.OpenDocument(&requests.OpenDocument{File: &data})
	if errors.Is(err, pdfiumerrors.ErrPassword) {
		return 0, &Error{"encrypted", "The PDF is password protected"}
	}
	if err != nil {
		return 0, errUnreadable
	}
	e.doc = opened.Document
	count, err := e.pdf.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: e.doc})
	if err != nil || count.PageCount < 1 {
		return 0, errUnreadable
	}
	if count.PageCount > MaxPDFPages {
		return 0, &Error{"too_many_pages", "The PDF has more than " + strconv.Itoa(MaxPDFPages) + " pages"}
	}
	return count.PageCount, nil
}

func (e *engine) extract(data []byte) (*BillExtraction, error) {
	pages, err := e.load(data)
	if err != nil {
		return nil, err
	}
	warnings := []string{}
	if pages > maxRenderedPages {
		warnings = append(warnings, fmt.Sprintf("Only the last %d of %d pages were scanned for a QR code", maxRenderedPages, pages))
	}

	// The first one found is the one the form is prefilled from.
	var found []foundSlip
	seen := map[string]bool{}
	todo := passes
	for _, number := range pageOrder(pages) {
		deadline := e.deadline
		if len(found) > 0 {
			deadline = e.moreDeadline
		}
		codes, by, err := e.decodePage(number, deadline, todo)
		if errors.Is(err, errTooSlow) {
			if len(found) == 0 {
				return nil, errTooSlow
			}
			warnings = append(warnings, "Not every page could be checked for further payment slips")
			break
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("Page %d could not be rendered for QR detection", number))
			e.logf("pdf page render failed %s", errs.Describe(err))
			continue
		}
		for _, c := range codes {
			if seen[c.text] {
				continue
			}
			seen[c.text] = true
			qr, err := qrbill.ParsePayload(c.text)
			var invalid *qrbill.ParseError
			if errors.As(err, &invalid) {
				warning := fmt.Sprintf("A QR-bill code was found on page %d but is invalid (%s)", number, invalid.Field)
				if !slices.Contains(warnings, warning) {
					warnings = append(warnings, warning)
				}
				continue
			}
			if err != nil {
				return nil, err
			}
			found = append(found, foundSlip{c, number, qr})
		}
		// Further slips are printed like the first: its pass is enough for them.
		if len(found) > 0 && by != nil && len(todo) == len(passes) {
			todo = []pass{*by}
		}
	}

	if len(found) == 0 && overdue(e.deadline) {
		return nil, errTooSlow
	}
	text, err := e.readText(pages)
	if err != nil {
		warnings = append(warnings, "The text of the PDF could not be read")
		e.logf("pdf text extraction failed %s", errs.Describe(err))
	}
	fromText := qrbill.ExtractFromText(text)

	out := &BillExtraction{Source: "none", Slips: []PaymentSlip{}}
	switch {
	case len(found) > 0:
		primary := found[0]
		sorted := slices.Clone(found)
		slices.SortStableFunc(sorted, inReadingOrder)
		for _, slip := range sorted {
			first := slip.qr == primary.qr
			fields := FieldsFromQR(slip.qr)
			if fields.InvoiceNumber == nil {
				fields.InvoiceNumber = fromText.Fields.InvoiceNumber
			}
			// The text has one due date, which is not that of every instalment.
			if first && fields.DueDate == nil {
				fields.DueDate = fromText.Fields.DueDate
			}
			out.Slips = append(out.Slips, PaymentSlip{slip.page, slip.qr, slip.text, fields, first})
			if first {
				out.Fields = fields
			}
		}
		out.Source, out.QR = "qr", primary.qr
		warnings = append(warnings, primary.qr.Warnings...)
		if len(out.Slips) > 1 {
			warnings = append(warnings, qrbill.SlipsWarning(len(out.Slips)))
		}
	case fromText.Confidence == "none":
		warnings = append(warnings, "No QR-bill and no bill data were found in the PDF")
	default:
		warnings = append(warnings, "No QR-bill was found; values were guessed from the text and need checking")
		out.Source, out.Fields = "text", fromText.Fields
	}
	out.Warnings = warnings
	return out, nil
}
