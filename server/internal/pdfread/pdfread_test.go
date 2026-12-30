package pdfread_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/example"
	"github.com/OrellBuehler/kept/server/internal/pdfread"
	"github.com/OrellBuehler/kept/server/internal/qrbill"
)

func file(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func extract(t *testing.T, data []byte, options pdfread.ExtractOptions) *pdfread.BillExtraction {
	t.Helper()
	out, err := pdfread.ExtractBillFromPDF(context.Background(), data, options)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func value(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func TestSlips(t *testing.T) {
	out := extract(t, file(t, "testdata/slips.pdf"), pdfread.ExtractOptions{})
	var got []string
	for _, s := range out.Slips {
		got = append(got, value(s.QR.Message))
	}
	if out.Source != "qr" || !slices.Equal(got, []string{"Full amount", "Instalment 1", "Instalment 2"}) {
		t.Fatal(out.Source, got)
	}
	// The last page is read first, its left slip prefills the form.
	if !out.Slips[1].Primary || value(out.Fields.DueDate) != "2030-12-31" || out.Slips[0].Fields.DueDate != nil {
		t.Error("primary slip", out.Fields.DueDate)
	}
	if value(out.Fields.CreditorIBAN) != example.Value("IBAN_CH") || value(out.Fields.InvoiceNumber) != "2030-5" {
		t.Error("fields")
	}
	if !slices.Equal(out.Warnings, []string{qrbill.SlipsWarning(3)}) {
		t.Error(out.Warnings)
	}
}

func TestScannedPage(t *testing.T) {
	out := extract(t, file(t, "../../../src/lib/testing/fixtures/bills/scanned-qr-bill.pdf"), pdfread.ExtractOptions{})
	if out.Source != "qr" || value(out.Fields.ReferenceType) != "QRR" || len(out.Warnings) != 0 {
		t.Fatal(out.Source, out.Warnings)
	}
}

func TestText(t *testing.T) {
	out := extract(t, file(t, "testdata/text.pdf"), pdfread.ExtractOptions{})
	f := out.Fields
	if out.Source != "text" || out.QR != nil || value(f.CreditorIBAN) != example.Value("IBAN_CH") ||
		f.Amount == nil || *f.Amount != 25000 || value(f.DueDate) != "2031-03-15" || value(f.InvoiceNumber) != "2024-77" {
		t.Fatal(out.Source, out.Warnings)
	}
}

func TestRows(t *testing.T) {
	rows, err := pdfread.ReadRows(context.Background(), file(t, "../../../src/lib/testing/fixtures/pension/certificate.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	for at, want := range map[int]string{
		0:  "Vorsorgeausweis gültig ab 01.01.2026",
		4:  "Altersguthaben am 01.01.2026\tCHF 46'250.00",
		9:  "63\t195'000.00\t4.72%\t9'204.00",
		13: "Maximal möglicher Einkauf\t30'000.00\tVorbezug für Wohneigentum möglich\t46'250.00",
	} {
		if len(rows) != 15 || rows[at] != want {
			t.Errorf("row %d of %d: got %q, want %q", at, len(rows), rows, want)
		}
	}

	rows, err = pdfread.ReadRows(context.Background(), file(t, "../../../src/lib/testing/fixtures/bills/scanned-qr-bill.pdf"))
	if err != nil || len(rows) != 0 {
		t.Errorf("a scan: got %q, %v", rows, err)
	}
	var unreadable *pdfread.Error
	if _, err := pdfread.ReadRows(context.Background(), file(t, "testdata/encrypted.pdf")); !errors.As(err, &unreadable) || unreadable.Code != "encrypted" {
		t.Errorf("encrypted: got %v", err)
	}
}

func TestLimits(t *testing.T) {
	slips := file(t, "testdata/slips.pdf")
	for name, c := range map[string]struct {
		data    []byte
		options pdfread.ExtractOptions
		code    string
	}{
		"not a PDF":   {[]byte("hello"), pdfread.ExtractOptions{}, "not_pdf"},
		"too large":   {make([]byte, pdfread.MaxPDFBytes+1), pdfread.ExtractOptions{}, "too_large"},
		"corrupt":     {[]byte("%PDF-1.4\nthis is not a pdf\n"), pdfread.ExtractOptions{}, "unreadable"},
		"truncated":   {slips[:len(slips)/4], pdfread.ExtractOptions{}, "unreadable"},
		"encrypted":   {file(t, "testdata/encrypted.pdf"), pdfread.ExtractOptions{}, "encrypted"},
		"out of time": {slips, pdfread.ExtractOptions{Budget: -1}, "unreadable"},
	} {
		_, err := pdfread.ExtractBillFromPDF(context.Background(), c.data, c.options)
		var failed *pdfread.Error
		if !errors.As(err, &failed) || failed.Code != c.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	out := extract(t, slips, pdfread.ExtractOptions{MoreSlipsBudget: -1})
	if len(out.Slips) != 2 || !slices.Contains(out.Warnings, "Not every page could be checked for further payment slips") {
		t.Error(len(out.Slips), out.Warnings)
	}
}

func TestCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pdfread.ExtractBillFromPDF(ctx, file(t, "testdata/text.pdf"), pdfread.ExtractOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// The compiled engines cannot be kept where nothing can be written; reading
// still works.
func TestNoTemporaryDirectory(t *testing.T) {
	t.Setenv("TMPDIR", "/proc/nowhere")
	if out := extract(t, file(t, "testdata/text.pdf"), pdfread.ExtractOptions{}); out.Source != "text" {
		t.Fatal(out.Source)
	}
}
