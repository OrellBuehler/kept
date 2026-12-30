package planning_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/web"

	_ "github.com/OrellBuehler/kept/server/internal/pages/planning"
)

func TestReadCertificate(t *testing.T) {
	read := func(data []byte) (string, error) {
		e := &web.Event{Ctx: context.Background(), User: &auth.SessionUser{ID: "someone"}, URL: &url.URL{Path: "/pension"}, Method: "POST"}
		f := &form.Form{}
		if data != nil {
			f.Entries = append(f.Entries, form.Entry{Name: "file", File: &form.File{Name: "certificate.pdf", Data: data}})
		}
		e.SetForm(f)
		out, err := web.Pages()["(app)/pension"].Actions["readCertificate"](e)
		if err != nil {
			return "", err
		}
		text, err := json.Marshal(out)
		return string(text), err
	}
	fixture := func(name string) []byte {
		data, err := os.ReadFile("../../../../src/lib/testing/fixtures/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}

	got, err := read(fixture("pension/certificate.pdf"))
	want := `"certificate":{"asOf":"2026-01-01","savings":4625000,"projected":21000000,"interestBps":125,"yearlyPension":1050000,"maxBuyIn":3000000,"homeWithdrawal":null,` +
		`"early":[{"age":63,"capital":19500000,"yearlyPension":920400},{"age":64,"capital":20200000,"yearlyPension":981720}]}`
	if err != nil || !strings.Contains(got, want) {
		t.Errorf("got %s, %v", got, err)
	}

	for name, c := range map[string]struct {
		data []byte
		want string
	}{
		"nothing chosen": {nil, "Choose a PDF file."},
		"not a pdf":      {[]byte("hello"), "That file is not a PDF."},
		"a scan":         {fixture("bills/scanned-qr-bill.pdf"), "This PDF is a scan without text. Enter the numbers yourself."},
		"another text":   {letter(t), "No pension numbers were found in this PDF. Enter them yourself."},
	} {
		_, err := read(c.data)
		var failure *web.Failure
		if !errors.As(err, &failure) || failure.Status != 400 {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if text, _ := json.Marshal(failure.Data); !strings.Contains(string(text), c.want) {
			t.Errorf("%s: got %s", name, text)
		}
	}
}

func letter(t *testing.T) []byte {
	data, err := os.ReadFile("../../pdfread/testdata/text.pdf")
	if err != nil {
		t.Fatal(err)
	}
	return data
}
