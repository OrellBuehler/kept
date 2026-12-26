package importers

// ParseCamt053 reads an ISO 20022 camt.053 (bank-to-customer statement). The
// entry parsing, sign, reversal, batch and external id rules are those of
// parseCamtDocument.
func ParseCamt053(xml string) ([]NormalizedStatement, error) {
	return parseCamtDocument(xml, camtSpec{"camt.053", "BkToCstmrStmt", "Stmt"})
}

// ParseCamt054 reads an ISO 20022 camt.054 (debit/credit notification):
// camt.054.001.02, .04, .08 and any other .001.NN (elements are read by
// meaning). A notification reports individual bookings, usually without
// balances: each Ntfctn becomes one statement with no opening or closing
// balance (nothing is made up). Entries are read by the same code as camt.053,
// so a booking carries the same external id whichever message it arrives in.
func ParseCamt054(xml string) ([]NormalizedStatement, error) {
	return parseCamtDocument(xml, camtSpec{"camt.054", "BkToCstmrDbtCdtNtfctn", "Ntfctn"})
}
