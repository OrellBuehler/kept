package bills

// What keeps a document alive, as conditions on documents. Every "is this file
// still used?" check goes through these, so that a new kind of reference is added
// in one place.
const (
	ofBills    = "EXISTS (SELECT 1 FROM bills WHERE bills.document_id = documents.id)"
	ofPayments = "EXISTS (SELECT 1 FROM transaction_documents WHERE transaction_documents.document_id = documents.id)"

	Referenced   = "(" + ofBills + " OR " + ofPayments + ")"
	Unreferenced = "NOT " + ofBills + " AND NOT " + ofPayments
)
