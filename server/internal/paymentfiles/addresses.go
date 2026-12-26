package paymentfiles

import (
	"context"
	"errors"
	"log"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/pdfread"
)

func same(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

// addressOnSlips is the address on the slip for the bill's IBAN, preferring the
// slip with the bill's reference.
func addressOnSlips(bill bills.View, slips []pdfread.PaymentSlip) *bills.Address {
	for _, exact := range []bool{true, false} {
		i := slices.IndexFunc(slips, func(s pdfread.PaymentSlip) bool {
			return s.QR.CreditorIBAN == *bill.CreditorIBAN && s.QR.Creditor.Town != nil && (!exact || same(s.QR.Reference, bill.Reference))
		})
		if i >= 0 {
			c := slips[i].QR.Creditor
			return &bills.Address{CreditorStreet: c.Street, CreditorHouseNumber: c.HouseNumber, CreditorPostalCode: c.PostalCode,
				CreditorTown: c.Town, CreditorCountry: &c.Country}
		}
	}
	return nil
}

func slipsOf(ctx context.Context, userID, documentID string) ([]pdfread.PaymentSlip, error) {
	document, err := bills.ReadDocument(ctx, userID, documentID)
	if errs.Is(err, errs.NotFoundCode) {
		log.Print("document for address extraction is missing")
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	extraction, err := pdfread.ExtractBillFromPDF(ctx, document.Bytes, pdfread.ExtractOptions{})
	var unreadable *pdfread.Error
	if errors.As(err, &unreadable) {
		log.Printf("address extraction failed %s", unreadable.Code)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return extraction.Slips, nil
}

type Filled struct {
	Filled int `json:"filled"`
	// NotFound counts the bills asked for that are still without an address.
	NotFound int `json:"notFound"`
}

func needsAddress(b bills.View) bool { return b.CreditorTown == nil || b.CreditorCountry == nil }

// FillAddresses reads the creditor address from the QR code of the bills' PDFs.
func FillAddresses(ctx context.Context, userID string, billIDs []string) (Filled, error) {
	var out Filled
	read := map[string][]pdfread.PaymentSlip{}
	for i, id := range billIDs {
		if slices.Contains(billIDs[:i], id) {
			continue
		}
		bill, err := bills.Get(ctx, userID, id)
		if errs.Is(err, errs.NotFoundCode) {
			out.NotFound++
			continue
		}
		if err != nil {
			return out, err
		}
		if !needsAddress(bill) {
			continue
		}
		saved := false
		if bill.DocumentID != nil && bill.CreditorIBAN != nil {
			slips, done := read[*bill.DocumentID]
			if !done {
				if slips, err = slipsOf(ctx, userID, *bill.DocumentID); err != nil {
					return out, err
				}
				read[*bill.DocumentID] = slips
			}
			if address := addressOnSlips(bill, slips); address != nil {
				saved, err = bills.SetCreditorAddress(ctx, userID, id, *address, func(now bills.View) bool {
					return !same(now.CreditorIBAN, bill.CreditorIBAN) || !needsAddress(now)
				})
				if err != nil {
					return out, err
				}
			}
		}
		if saved {
			out.Filled++
		} else {
			out.NotFound++
		}
	}
	return out, nil
}
