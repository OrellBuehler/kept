package bills

import (
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// ReadUpload is the `file` field of a form, within the size limit. The second
// result says what is wrong with it, "" when nothing is.
func ReadUpload(f *form.Form) (*form.File, string) {
	file := f.File("file")
	if file == nil || len(file.Data) == 0 {
		return nil, "Choose a PDF file."
	}
	if len(file.Data) > MaxDocumentBytes {
		return nil, PDFErrorMessage("too_large")
	}
	return file, ""
}

// UploadFailure refuses an upload.
func UploadFailure(action, message string) (any, error) {
	return web.Fail(400, jsonx.Object{
		{Key: "action", Value: action},
		{Key: "errors", Value: form.Error("file", message)},
		{Key: "values", Value: jsonx.Object{}},
	})
}
