// Package paymentfiles turns open bills into one payment file (pain.001) to upload
// in the e-banking, and remembers which bills were in one.
package paymentfiles

import (
	"cmp"
	"context"
	"encoding/hex"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/bills"
	"github.com/OrellBuehler/kept/server/internal/crypto"
	"github.com/OrellBuehler/kept/server/internal/dashboard"
	"github.com/OrellBuehler/kept/server/internal/dates"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/forecast"
	"github.com/OrellBuehler/kept/server/internal/iban"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/reference"
)

// Problem is what a bill lacks to go into a file.
type Problem struct {
	// Code is no_iban, no_amount, no_creditor_name, no_address, unsupported or reference.
	Code    string `json:"code"`
	Message string `json:"message"`
	// Field is the bill form field to change.
	Field string `json:"field"`
}

type LastFile struct {
	CreatedAt     int64  `json:"createdAt"`
	ExecutionDate string `json:"executionDate"`
}

type PayableBill struct {
	ID           string  `json:"id"`
	CreditorName *string `json:"creditorName"`
	CreditorIBAN *string `json:"creditorIban"`
	bills.Address
	InvoiceNumber     *string   `json:"invoiceNumber"`
	DocumentID        *string   `json:"documentId"`
	ExpectedAccountID *string   `json:"expectedAccountId"`
	Amount            *int64    `json:"amount"`
	Currency          string    `json:"currency"`
	Remaining         *int64    `json:"remaining"`
	DueDate           *string   `json:"dueDate"`
	Overdue           bool      `json:"overdue"`
	Problems          []Problem `json:"problems"`
	// LastFile is the newest payment file this bill was in.
	LastFile *LastFile `json:"lastFile"`
	// MaybePaid: a payment that may be this bill's is not linked to it yet.
	MaybePaid bool `json:"maybePaid"`
}

type PayingAccount struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	IBAN     string `json:"iban"`
}

type RecentFile struct {
	ID          string `db:"id" json:"id"`
	CreatedAt   int64  `db:"-" json:"createdAt"`
	AccountName string `db:"account_name" json:"accountName"`
	Count       int64  `db:"count" json:"count"`
	// ExecutionDate is nil when each payment is on its bill's due date.
	ExecutionDate *string `db:"execution_date" json:"executionDate"`
}

func unpaid(b bills.WithStatus) bool {
	return b.Kind == "invoice" && (b.Status == "open" || b.Status == "partially_paid") && (b.Remaining == nil || *b.Remaining > 0)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Problems are the reasons a bill cannot go into a file.
func Problems(bill bills.WithStatus) []Problem {
	problems := []Problem{}
	add := func(code, message, field string) { problems = append(problems, Problem{code, message, field}) }
	referenceType, ref := deref(bill.ReferenceType), deref(bill.Reference)
	switch account := deref(bill.CreditorIBAN); {
	case bill.CreditorIBAN == nil || !iban.Valid(account):
		add("no_iban", "Add the IBAN to pay to.", "creditorIban")
	case PaymentKind(account, bill.Currency) == nil:
		add("unsupported", "A payment file only works for CHF or EUR to Swiss and Liechtenstein accounts, and for EUR to other SEPA countries.", "currency")
	case iban.IsQR(account):
		if referenceType != "QRR" || !reference.ValidQRR(ref) {
			add("reference", "A QR-IBAN needs its QR reference.", "reference")
		}
	case referenceType == "QRR":
		add("reference", "A QR reference needs a QR-IBAN.", "creditorIban")
	case referenceType == "SCOR" && !reference.ValidSCOR(ref):
		add("reference", "The payment reference is not valid.", "reference")
	}
	if bill.Remaining == nil {
		add("no_amount", "Add the amount.", "amount")
	}
	if PaymentText(bill.CreditorName, 70) == "" {
		add("no_creditor_name", "Add who the bill is from.", "creditorName")
	}
	if PaymentText(bill.CreditorTown, 35) == "" || bill.CreditorCountry == nil {
		sender := "the sender"
		if bill.CreditorName != nil {
			sender = *bill.CreditorName
		}
		add("no_address", "Add the town and country of "+sender+".", "creditorTown")
	}
	return problems
}

// lastFiles is the newest payment file of each bill that was in one.
func lastFiles(ctx context.Context, userID string) (map[string]*LastFile, error) {
	rows, err := db.All[struct {
		BillID        string     `db:"bill_id"`
		ExecutionDate string     `db:"execution_date"`
		CreatedAt     db.Instant `db:"created_at"`
	}](ctx, `SELECT i.bill_id, i.execution_date, f.created_at FROM payment_file_items i
		JOIN payment_files f ON f.id = i.payment_file_id WHERE i.user_id = ? ORDER BY f.created_at, f.seq, i.id`, userID)
	out := map[string]*LastFile{}
	for _, r := range rows {
		out[r.BillID] = &LastFile{r.CreatedAt.Ms(), r.ExecutionDate}
	}
	return out, err
}

type Payable struct {
	Bills []PayableBill `json:"bills"`
	// PaidCheckFailed: the search for payments already made failed, so MaybePaid is unknown.
	PaidCheckFailed bool `json:"paidCheckFailed"`
}

// PayableBills is every unpaid invoice, the earliest due first, undated last.
func PayableBills(ctx context.Context, userID, today string) (Payable, error) {
	out := Payable{Bills: []PayableBill{}}
	views, err := bills.Views(ctx, userID, today)
	if err != nil {
		return out, err
	}
	files, err := lastFiles(ctx, userID)
	if err != nil {
		return out, err
	}
	paid := map[string]bool{}
	// Unclear ones too: paying twice is worse than a question too many.
	preview, err := bills.PreviewMatching(ctx, userID)
	if err != nil {
		out.PaidCheckFailed = true
		log.Printf("payment check for payable bills failed: %s", errs.Describe(err))
	}
	for _, s := range preview.Suggestions {
		paid[s.BillID] = true
	}
	for _, b := range views {
		if !unpaid(b) {
			continue
		}
		out.Bills = append(out.Bills, PayableBill{
			ID: b.ID, CreditorName: b.CreditorName, CreditorIBAN: b.CreditorIBAN, Address: b.Address, InvoiceNumber: b.InvoiceNumber,
			DocumentID: b.DocumentID, ExpectedAccountID: b.ExpectedAccountID, Amount: b.Amount, Currency: b.Currency,
			Remaining: b.Remaining, DueDate: b.DueDate, Overdue: b.Overdue, Problems: Problems(b), LastFile: files[b.ID], MaybePaid: paid[b.ID],
		})
	}
	slices.SortFunc(out.Bills, func(a, b PayableBill) int {
		due := func(p PayableBill) string {
			if p.DueDate == nil {
				return "9999-99-99"
			}
			return *p.DueDate
		}
		return cmp.Or(strings.Compare(due(a), due(b)), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

func canPayFrom(account *string) bool {
	if account == nil {
		return false
	}
	number := iban.Normalize(*account)
	return (strings.HasPrefix(number, "CH") || strings.HasPrefix(number, "LI")) && iban.Valid(number) && !iban.IsQR(number)
}

type Accounts struct {
	Accounts         []PayingAccount `json:"accounts"`
	DefaultAccountID *string         `json:"defaultAccountId"`
}

// PayingAccounts are the accounts a file can be paid from, and the one to offer first.
func PayingAccounts(ctx context.Context, userID string) (Accounts, error) {
	out := Accounts{Accounts: []PayingAccount{}}
	own, err := ledger.ListAccounts(ctx, userID, "")
	if err != nil {
		return out, err
	}
	own = slices.DeleteFunc(own, func(a ledger.AccountView) bool { return a.Archived || !canPayFrom(a.IBAN) })
	for _, a := range own {
		out.Accounts = append(out.Accounts, PayingAccount{a.ID, a.Name, a.Currency, *a.IBAN})
	}
	settings, err := forecast.ListAccountSettings(ctx, userID)
	if err != nil {
		return out, err
	}
	defaults := map[string]bool{}
	for _, s := range settings {
		defaults[s.AccountID] = s.DefaultPayment
	}
	views, err := bills.Views(ctx, userID, "0000-01-01")
	if err != nil {
		return out, err
	}
	uses, most := map[string]int{}, 0
	for _, b := range views {
		if b.ExpectedAccountID != nil {
			uses[*b.ExpectedAccountID]++
		}
	}
	for _, a := range own {
		most = max(most, uses[a.ID])
	}
	for _, fits := range []func(a ledger.AccountView) bool{
		func(a ledger.AccountView) bool { return defaults[a.ID] && a.Currency == "CHF" },
		func(a ledger.AccountView) bool { return defaults[a.ID] },
		func(a ledger.AccountView) bool { return most > 0 && uses[a.ID] == most },
		func(a ledger.AccountView) bool { return a.Type == "current" },
		func(a ledger.AccountView) bool { return dashboard.IsSpendingAccount(a.Type) },
		func(ledger.AccountView) bool { return true },
	} {
		if i := slices.IndexFunc(own, fits); i >= 0 {
			out.DefaultAccountID = &own[i].ID
			break
		}
	}
	return out, nil
}

const maxDaysAhead = 365

// ExecutionDay is the day to ask the bank for: not before today, and not on a weekend.
func ExecutionDay(wanted, today string) string {
	date := max(wanted, today)
	switch dates.Parse(date).Weekday() {
	case time.Saturday:
		return dates.AddDays(date, 2)
	case time.Sunday:
		return dates.AddDays(date, 1)
	}
	return date
}

func LatestExecutionDate(today string) string { return dates.AddDays(today, maxDaysAhead) }

type Created struct {
	ID       string `json:"id"`
	FileName string `json:"fileName"`
	XML      string `json:"xml"`
	Count    int    `json:"count"`
}

// Create makes a file of the bills and records that they are in one.
func Create(ctx context.Context, userID string, in Input) (Created, error) {
	return createAt(ctx, userID, in, db.Now())
}

func createAt(ctx context.Context, userID string, in Input, now db.Instant) (Created, error) {
	createdAt := time.UnixMilli(now.Ms()).Format("2006-01-02T15:04:05")
	today := createdAt[:10]
	latest := LatestExecutionDate(today)
	if in.When == "date" {
		if *in.Date < today {
			return Created{}, errs.ForField(errs.Invalid, "Choose today or a later date.", "date")
		}
		if *in.Date > latest {
			return Created{}, errs.ForField(errs.Invalid, "Choose a date within the next year.", "date")
		}
	}
	messageID := "KEPT-" + hex.EncodeToString(crypto.RandomBytes(12))

	return db.TxValue(ctx, locks.Bills(userID), func(ctx context.Context) (Created, error) {
		var none Created
		account, err := db.First[struct {
			Name     string  `db:"name"`
			IBAN     *string `db:"iban"`
			Archived bool    `db:"archived"`
			BIC      *string `db:"bic"`
		}](ctx, `SELECT a.name, a.iban, a.archived, i.bic FROM accounts a
			LEFT JOIN institutions i ON i.id = a.institution_id AND i.user_id = ? WHERE a.user_id = ? AND a.id = ? LIMIT 1`,
			userID, userID, in.AccountID)
		if err != nil {
			return none, err
		}
		if account == nil {
			return none, errs.NotFound("Account")
		}
		if account.Archived || !canPayFrom(account.IBAN) {
			return none, errs.ForField(errs.Invalid, "Choose an account with a Swiss or Liechtenstein IBAN that is not a QR-IBAN.", "accountId")
		}

		all, err := bills.Views(ctx, userID, today)
		if err != nil {
			return none, err
		}
		views := map[string]bills.WithStatus{}
		for _, b := range all {
			views[b.ID] = b
		}
		filed, err := lastFiles(ctx, userID)
		if err != nil {
			return none, err
		}
		payments := make([]Payment, len(in.BillIDs))
		for i, id := range in.BillIDs {
			bill, ok := views[id]
			if !ok {
				return none, errs.NotFound("Bill")
			}
			label := "A bill"
			if s := bills.Summary(bill.View); s != nil {
				label = *s
			}
			if !unpaid(bill) {
				return none, errs.New(errs.Conflict, label+": there is nothing left to pay.")
			}
			if filed[id] != nil && !slices.Contains(in.RepeatBillIDs, id) {
				return none, errs.New(errs.Conflict, label+" is already in a payment file. Check the list before you download again.")
			}
			if problems := Problems(bill); len(problems) > 0 {
				return none, errs.New(errs.Invalid, label+": "+problems[0].Message)
			}
			wanted := today
			if in.When == "date" {
				wanted = *in.Date
			} else if bill.DueDate != nil {
				wanted = *bill.DueDate
			}
			if wanted > latest {
				return none, errs.New(errs.Invalid, label+": it is due more than a year from now. Choose a date instead.")
			}
			message := bill.Message
			// The invoice number only stands in where no reference names the bill.
			if t := deref(bill.ReferenceType); t != "QRR" && t != "SCOR" {
				if text := PaymentText(bill.Message, 140); text != "" {
					message = &text
				} else {
					message = bill.InvoiceNumber
				}
			}
			payments[i] = Payment{
				EndToEndID: "E-" + hex.EncodeToString(crypto.RandomBytes(16)), InstructionID: messageID + "-" + strconv.Itoa(i+1),
				Amount: *bill.Remaining, Currency: bill.Currency, ExecutionDate: ExecutionDay(wanted, today),
				Creditor: Creditor{Name: *bill.CreditorName, IBAN: *bill.CreditorIBAN, Street: bill.CreditorStreet, HouseNumber: bill.CreditorHouseNumber,
					PostalCode: bill.CreditorPostalCode, Town: *bill.CreditorTown, Country: *bill.CreditorCountry},
				Reference: bill.Reference, ReferenceType: bill.ReferenceType, Message: message,
			}
		}

		xml, err := BuildPain001(Content{MessageID: messageID, CreatedAt: createdAt, InitiatingParty: in.DebtorName,
			Debtor: Debtor{in.DebtorName, *account.IBAN, account.BIC}, Payments: payments})
		if err != nil {
			return none, err
		}

		var executionDate *string
		if in.When == "date" {
			executionDate = new(ExecutionDay(*in.Date, today))
		}
		file, err := db.InsertRow[model.PaymentFile](ctx, "payment_files", db.Values{"user_id": userID, "account_id": in.AccountID,
			"message_id": messageID, "execution_date": executionDate, "debtor_name": in.DebtorName, "count": len(payments)})
		if err != nil {
			return none, err
		}
		rows := make([]db.Values, len(payments))
		for i, p := range payments {
			rows[i] = db.Values{"user_id": userID, "payment_file_id": file.ID, "bill_id": in.BillIDs[i], "amount": p.Amount,
				"currency": p.Currency, "execution_date": p.ExecutionDate, "end_to_end_id": p.EndToEndID}
		}
		if err := db.InsertAll(ctx, "payment_file_items", rows, ""); err != nil {
			return none, err
		}
		snapshot, err := Snapshot(ctx, *file)
		if err != nil {
			return none, err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "payment_file.create", EntityID: file.ID, Summary: &account.Name, After: snapshot})
		return Created{ID: file.ID, FileName: "kept-payments-" + today + ".xml", XML: xml, Count: len(payments)}, err
	})
}

// Get is a file of the user, nil when there is none with that id.
func Get(ctx context.Context, userID, id string) (*model.PaymentFile, error) {
	return db.First[model.PaymentFile](ctx, "SELECT "+db.Cols[model.PaymentFile]("")+" FROM payment_files WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
}

// Snapshot is a file with its bills as the change log keeps it.
func Snapshot(ctx context.Context, file model.PaymentFile) (audit.Snapshot, error) {
	rows, err := db.All[model.PaymentFileItem](ctx, "SELECT "+db.Cols[model.PaymentFileItem]("")+
		" FROM payment_file_items WHERE user_id = ? AND payment_file_id = ? ORDER BY id", file.UserID, file.ID)
	items := []audit.Snapshot{}
	for _, i := range rows {
		items = append(items, audit.Snapshot{"id": i.ID, "billId": i.BillID, "amount": i.Amount, "currency": i.Currency,
			"executionDate": i.ExecutionDate, "endToEndId": i.EndToEndID})
	}
	return audit.Snapshot{"accountId": file.AccountID, "messageId": file.MessageID, "executionDate": file.ExecutionDate,
		"debtorName": file.DebtorName, "count": file.Count, "createdAt": file.CreatedAt.Ms(), "items": items}, err
}

// AccountName is the name of the account a file is paid from, nil when it is gone.
func AccountName(ctx context.Context, file model.PaymentFile) (*string, error) {
	return db.First[string](ctx, "SELECT name FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", file.UserID, file.AccountID)
}

// Discard is for a file that was never uploaded: it forgets that its bills were in it.
func Discard(ctx context.Context, userID, id string) error {
	return db.TxLock(ctx, locks.Bills(userID), func(ctx context.Context) error {
		file, err := Get(ctx, userID, id)
		if err != nil {
			return err
		}
		if file == nil {
			return errs.NotFound("Payment file")
		}
		before, err := Snapshot(ctx, *file)
		if err != nil {
			return err
		}
		name, err := AccountName(ctx, *file)
		if err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "payment_files", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "payment_file.delete", EntityID: id, Summary: name, Before: before})
		return err
	})
}

// LastDebtorName is the account holder's name as written into the newest payment file.
func LastDebtorName(ctx context.Context, userID string) (*string, error) {
	return db.First[string](ctx, "SELECT debtor_name FROM payment_files WHERE user_id = ? ORDER BY created_at DESC, seq DESC, id LIMIT 1", userID)
}

// Recent are the newest files, five unless limit says otherwise.
func Recent(ctx context.Context, userID string, limit ...int) ([]RecentFile, error) {
	most := 5
	if len(limit) > 0 {
		most = limit[0]
	}
	rows, err := db.All[struct {
		RecentFile
		Created db.Instant `db:"created_at"`
	}](ctx, `SELECT f.id, f.created_at, a.name AS account_name, f.count, f.execution_date FROM payment_files f
		JOIN accounts a ON a.id = f.account_id WHERE f.user_id = ? AND a.user_id = ? ORDER BY f.created_at DESC, f.seq DESC, f.id LIMIT ?`,
		userID, userID, most)
	out := make([]RecentFile, len(rows))
	for i, r := range rows {
		out[i] = r.RecentFile
		out[i].CreatedAt = r.Created.Ms()
	}
	return out, err
}
