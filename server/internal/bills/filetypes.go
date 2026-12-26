package bills

import (
	"strings"

	"github.com/OrellBuehler/kept/server/internal/errs"
)

// FileExtensions are the types a receipt may have, with the ending its name gets.
var FileExtensions = map[string]string{
	PDFMime:      ".pdf",
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

const (
	ReceiptTypeMessage = "Choose a PDF or a photo (JPEG, PNG or WebP)."
	HEICMessage        = "This photo format (HEIC) is not supported. Save it as JPEG."
)

var heicBrands = []string{"heic", "heix", "hevc", "hevx", "heim", "heis", "mif1"}

// slice is the bytes from..to of data, as far as it reaches.
func slice(data []byte, from, to int) string {
	return string(data[min(from, len(data)):min(to, len(data))])
}

// DetectFileType judges a file by its first bytes, "" when it is none of
// FileExtensions; the declared type is never trusted.
func DetectFileType(data []byte) string {
	switch {
	case HasPDFMagic(data):
		return PDFMime
	case strings.HasPrefix(string(data[:min(3, len(data))]), "\xff\xd8\xff"):
		return "image/jpeg"
	case slice(data, 0, 8) == "\x89PNG\r\n\x1a\n":
		return "image/png"
	case slice(data, 0, 4) == "RIFF" && slice(data, 8, 12) == "WEBP":
		return "image/webp"
	}
	return ""
}

func isHEIC(data []byte) bool {
	if slice(data, 4, 8) != "ftyp" {
		return false
	}
	brand := slice(data, 8, 12)
	for _, b := range heicBrands {
		if b == brand {
			// AVIF shares the generic `mif1` brand.
			return !strings.Contains(slice(data, 12, 32), "avif")
		}
	}
	return false
}

// SniffReceiptType is the type of a receipt file; it refuses everything else.
func SniffReceiptType(data []byte) (string, error) {
	if t := DetectFileType(data); t != "" {
		return t, nil
	}
	message := ReceiptTypeMessage
	if isHEIC(data) {
		message = HEICMessage
	}
	return "", errs.ForField(errs.Invalid, message, "file")
}

func ExtensionMatches(fileName, mimeType string) bool {
	name := strings.ToLower(fileName)
	if mimeType == "image/jpeg" && strings.HasSuffix(name, ".jpeg") {
		return true
	}
	return strings.HasSuffix(name, FileExtensions[mimeType])
}
