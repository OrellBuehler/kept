// Package imports takes uploaded files from the upload to the mapping of their columns.
package imports

import (
	"github.com/OrellBuehler/kept/server/internal/importers"
)

// IsStatementFormat tells the formats that name their account and carry their
// own structure from csv and xlsx, which need a column mapping.
func IsStatementFormat(format string) bool {
	return format == "camt053" || format == "camt054" || format == "mt940"
}

// ParseStatementFile reads a camt.053, camt.054 or MT940 file. camt is XML read
// as UTF-8; MT940 is decoded like a CSV with automatic encoding.
func ParseStatementFile(format string, data []byte) ([]importers.NormalizedStatement, error) {
	switch format {
	case "camt053":
		return importers.ParseCamt053(importers.DecodeUTF8(data))
	case "camt054":
		return importers.ParseCamt054(importers.DecodeUTF8(data))
	}
	text, err := importers.DecodeText(data)
	if err != nil {
		return nil, err
	}
	return importers.ParseMt940(text)
}
