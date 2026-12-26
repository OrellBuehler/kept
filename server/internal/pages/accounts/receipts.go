package accounts

import (
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/receipts"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var receiptActions = map[string]web.Action{
	"addReceipt": onPayment("addReceipt", []string{"transactionId"}, one("transactionId"), itself,
		func(s submission, existing *ledger.TransactionView, _ string) (web.M, error) {
			files, err := receipts.ReadFiles(s.e.Ctx, s.userID, existing.ID, s.form)
			if err != nil {
				return nil, err
			}
			ids := []string{}
			for _, file := range files {
				added, err := receipts.Add(s.e.Ctx, s.userID, existing.ID, file)
				if err != nil {
					return nil, err
				}
				ids = append(ids, added.ID)
			}
			return web.M{"id": existing.ID, "receiptIds": ids}, nil
		}),
	"removeReceipt": onPayment("removeReceipt", []string{"transactionId", "receiptId"}, two("transactionId", "receiptId"),
		func(in [2]string) string { return in[0] },
		func(s submission, existing *ledger.TransactionView, in [2]string) (web.M, error) {
			return web.M{"id": existing.ID}, receipts.Remove(s.e.Ctx, s.userID, existing.ID, in[1])
		}),
}

var rfc5987 = strings.NewReplacer("'", "%27", "(", "%28", ")", "%29", "*", "%2A")

func receiptFile(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	found, err := receipts.Read(e.Ctx, user.ID, e.Params["id"], e.Params["receiptId"])
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	// From the bytes: a file shared with an integration may carry a declared type.
	contentType := bills.DetectFileType(found.Bytes)
	disposition := "inline"
	if contentType == "" || e.URL.Query().Has("download") {
		disposition = "attachment"
	}
	policy := "default-src 'none'; frame-ancestors 'self'"
	if contentType == bills.PDFMime {
		policy = "default-src 'none'; object-src 'none'; frame-ancestors 'self'"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return web.NewResponse(200, contentType, found.Bytes).
		Set("Content-Length", strconv.Itoa(len(found.Bytes))).
		Set("Content-Disposition", disposition+"; filename*=UTF-8''"+rfc5987.Replace(js.EncodeURIComponent(found.Receipt.FileName))).
		Set("X-Content-Type-Options", "nosniff").
		Set("Content-Security-Policy", policy).
		Set("Cache-Control", "private, no-store").
		Set("Referrer-Policy", "no-referrer"), nil
}

func init() {
	web.RegisterEndpoint(web.Endpoint{Route: "(app)/payments/[id]/receipts/[receiptId]", App: "payments/[id]/receipts/[receiptId]", Methods: map[string]web.Handler{"GET": receiptFile}})
}
