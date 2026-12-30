// Package pdfread gets the bill data out of an uploaded PDF: the Swiss QR codes
// of its pages and, failing that, what its text says. Of other documents it
// gives the printed rows.
//
// The PDF is untrusted and reading it is memory heavy, so it happens in a child
// process: the running binary started again with the argument "pdf-extract" or
// "pdf-rows", which reads the PDF from stdin and writes the result as JSON to stdout. A
// crash or a memory bomb ends the child only, and its memory is free again as
// soon as the upload is read. The child is served by this package's init, so
// every binary that imports it can be that child.
package pdfread

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/OrellBuehler/kept/server/internal/qrbill"
)

const (
	MaxPDFBytes = 20 * 1024 * 1024
	MaxPDFPages = 200
	// Pages rendered for QR detection: the last one first, then back to front.
	maxRenderedPages = 12
	ExtractionBudget = 20 * time.Second
	maxTextChars     = 2_000_000
	// Codes this close in height (in pixels of the render) are one row.
	sameRowPx = 100
)

type BillFields = qrbill.BillFields

// PaymentSlip is one of the distinct payment slips of a PDF.
type PaymentSlip struct {
	Page int          `json:"page"`
	QR   *qrbill.Bill `json:"qr"`
	// The payload of the code as printed. Stays on the server.
	Text string `json:"text"`
	// What a bill for this slip is prefilled with.
	Fields BillFields `json:"fields"`
	// The slip that QR and Fields of the extraction come from.
	Primary bool `json:"primary"`
}

type BillExtraction struct {
	// "qr": a valid Swiss QR-bill was decoded. "text": heuristics only. "none": nothing found.
	Source string       `json:"source"`
	QR     *qrbill.Bill `json:"qr"`
	Fields BillFields   `json:"fields"`
	// Every distinct QR-bill slip in reading order; empty unless Source is "qr".
	Slips    []PaymentSlip `json:"slips"`
	Warnings []string      `json:"warnings"`
}

// Error is a PDF that cannot be read. Code is "too_large", "not_pdf",
// "encrypted", "too_many_pages" or "unreadable".
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

var (
	errUnreadable = &Error{"unreadable", "The PDF could not be read"}
	errTooSlow    = &Error{"unreadable", "Reading the PDF took too long and was stopped"}
)

// ExtractOptions shortens the time limits; zero means the usual one.
type ExtractOptions struct {
	Budget time.Duration
	// How long into the budget further slips are still looked for.
	MoreSlipsBudget time.Duration
}

// What the child writes: exactly one of Extraction, Rows, Error and Failure.
type reply struct {
	Extraction *BillExtraction `json:"extraction,omitempty"`
	Rows       *[]string       `json:"rows,omitempty"`
	Error      *Error          `json:"error,omitempty"`
	// The reader itself could not run.
	Failure string   `json:"failure,omitempty"`
	Log     []string `json:"log,omitempty"`
}

const (
	billArgument = "pdf-extract"
	rowsArgument = "pdf-rows"
	// Time on top of the budget before the child is killed: starting it, compiling
	// PDFium the first time and reading the text.
	childGrace = 60 * time.Second
)

// Rendering is CPU and memory heavy: concurrent uploads queue rather than
// multiply peak memory.
var queue = make(chan struct{}, 1)

// ExtractBillFromPDF reads a Swiss QR-bill (pages rendered and scanned), then
// tries the text. Finding nothing is not an error; an oversized, non-PDF,
// encrypted or unreadable input is an *Error. Scanned (image-only) bills without
// a readable QR code yield source "none".
func ExtractBillFromPDF(ctx context.Context, data []byte, options ExtractOptions) (*BillExtraction, error) {
	budget := options.Budget
	if budget == 0 {
		budget = ExtractionBudget
	}
	more := options.MoreSlipsBudget
	if more == 0 {
		// Leaves time to read the text once a slip is found.
		more = budget * 3 / 4
	}
	r, err := runChild(ctx, billArgument, data, budget, more)
	if err != nil {
		return nil, err
	}
	return r.Extraction, nil
}

// ReadRows gives the text of the first pages row by row as it is printed: what
// stands at the same height is one row, and a wide space in it is a tab. A
// scan without a text layer has no rows. The errors are those of
// ExtractBillFromPDF.
func ReadRows(ctx context.Context, data []byte) ([]string, error) {
	r, err := runChild(ctx, rowsArgument, data, ExtractionBudget, 0)
	if err != nil {
		return nil, err
	}
	return *r.Rows, nil
}

func runChild(ctx context.Context, task string, data []byte, budget, more time.Duration) (*reply, error) {
	if len(data) > MaxPDFBytes {
		return nil, &Error{"too_large", "The PDF is larger than " + strconv.Itoa(MaxPDFBytes/(1024*1024)) + " MB"}
	}
	if !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
		return nil, &Error{"not_pdf", "The file is not a PDF"}
	}
	select {
	case queue <- struct{}{}:
		defer func() { <-queue }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("pdf reader: %w", err)
	}
	limit := max(budget, 0) + childGrace
	timed, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(timed, self, task,
		strconv.FormatInt(int64(budget), 10), strconv.FormatInt(int64(more), 10))
	cmd.Stdin = bytes.NewReader(data)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.WaitDelay = time.Second
	// The reader of untrusted files gets none of the server's keys and passwords.
	cmd.Env = []string{"TMPDIR=" + os.TempDir()}
	// stderr stays unset: a crash trace of a PDF library may quote the document.
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("pdf reader: %w", err)
	}
	err = cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case timed.Err() != nil:
		return nil, errTooSlow
	}
	var r reply
	if err != nil || json.Unmarshal(out.Bytes(), &r) != nil {
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			return nil, fmt.Errorf("pdf reader: %w", err)
		}
		log.Printf("pdf reader ended without a result: %v", cmd.ProcessState)
		return nil, errUnreadable
	}
	for _, line := range r.Log {
		log.Print(line)
	}
	switch {
	case r.Error != nil:
		return nil, r.Error
	case task == billArgument && r.Extraction != nil, task == rowsArgument && r.Rows != nil:
		return &r, nil
	}
	return nil, errors.New("pdf reader: " + r.Failure)
}
