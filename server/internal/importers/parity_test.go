package importers

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OrellBuehler/kept/server/internal/parity"
)

func TestParity(t *testing.T) {
	parity.Run(t, parity.Funcs{
		"importers/camt053.parseCamt053": ParseCamt053,
		"importers/camt054.parseCamt054": ParseCamt054,
		"importers/csv.detectColumns":    DetectColumns,
		"importers/csv.parseCsvFile":     ParseCsvFile,
		"importers/csv.parseTabular":     ParseTabular,
		"importers/csv.parseXlsxFile":    ParseXlsxFile,
		"importers/csv.previewTabular":   PreviewTabular,
		"importers/mapping.parseMappingProfile": func(_ context.Context, input json.RawMessage) (CsvMappingProfile, error) {
			return ParseMappingProfile(input)
		},
		"importers/mt940.parseMt940":         ParseMt940,
		"importers/tabular.decodeText":       DecodeText,
		"importers/tabular.detectDelimiter":  DetectDelimiter,
		"importers/tabular.parseCsvText":     ParseCsvText,
		"importers/tabular.readCsv":          ReadCsv,
		"importers/xlsx.numberToPlainString": NumberToPlainString,
		"importers/xlsx.readXlsx":            ReadXlsx,
	}, nil)
}
