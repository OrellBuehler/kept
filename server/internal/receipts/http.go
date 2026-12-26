package receipts

import (
	"context"
	"fmt"

	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
)

// ReadFiles are the `file` fields of a multipart form. All are checked before any
// is stored, so a refused file does not leave half of the selection attached.
func ReadFiles(ctx context.Context, userID, transactionID string, f *form.Form) ([]File, error) {
	var files []*form.File
	for _, file := range f.Files("file") {
		if len(file.Data) > 0 {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		return nil, errs.ForField(errs.Invalid, bills.ReceiptTypeMessage, "file")
	}
	attached, err := Count(ctx, userID, transactionID)
	if err != nil {
		return nil, err
	}
	if attached+len(files) > MaxPerPayment {
		return nil, TooMany()
	}
	for _, file := range files {
		if len(file.Data) > bills.MaxDocumentBytes {
			return nil, errs.ForField(errs.Invalid, fmt.Sprintf("The file is larger than %d MB.", bills.MaxDocumentBytes/(1024*1024)), "file")
		}
	}
	out := make([]File, len(files))
	for i, file := range files {
		if _, err := bills.SniffReceiptType(file.Data); err != nil {
			return nil, err
		}
		out[i] = File{file.Data, file.Name}
	}
	return out, nil
}
