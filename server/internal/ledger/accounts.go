package ledger

import (
	"context"
	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/balances"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/goals"
	"github.com/OrellBuehler/kept/server/internal/locks"
	"github.com/OrellBuehler/kept/server/internal/model"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
	"github.com/OrellBuehler/kept/server/internal/transfers"
)

const pensionCurrency = "CHF"

type InstitutionRef struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Color       *string `json:"color"`
	LogoVersion *string `json:"logoVersion"`
	WebsiteURL  *string `json:"websiteUrl"`
}

type AccountHoldings struct {
	Value     int64 `json:"value"`
	Cost      int64 `json:"cost"`
	Estimated bool  `json:"estimated"`
}

type AccountView struct {
	ID       string  `db:"id" json:"id"`
	Name     string  `db:"name" json:"name"`
	Type     string  `db:"type" json:"type"`
	Currency string  `db:"currency" json:"currency"`
	IBAN     *string `db:"iban" json:"iban"`
	// ContractNumber is the pillar 3a provider's.
	ContractNumber *string `db:"contract_number" json:"contractNumber"`
	// WebsiteURL is the account's own portal; the institution's is the fallback.
	WebsiteURL *string `db:"website_url" json:"websiteUrl"`
	// DepositIBAN is the IBAN (for pillar 3a usually a QR-IBAN) payments go to.
	DepositIBAN    *string `db:"deposit_iban" json:"depositIban"`
	OpeningBalance int64   `db:"opening_balance" json:"openingBalance"`
	OpeningDate    *string `db:"opening_date" json:"openingDate"`
	// NoticeMonths is the notice before the balance can be withdrawn; nil means available now.
	NoticeMonths *int64 `db:"notice_months" json:"noticeMonths"`
	// FreeWithdrawal is withdrawable without notice per period; needs NoticeMonths.
	FreeWithdrawal       *int64  `db:"free_withdrawal" json:"freeWithdrawal"`
	FreeWithdrawalPeriod *string `db:"free_withdrawal_period" json:"freeWithdrawalPeriod"`
	// FillFromTransfers creates the counter-transaction here when another
	// account shows a transfer to this IBAN.
	FillFromTransfers bool `db:"fill_from_transfers" json:"fillFromTransfers"`
	// TradesMoveCash: buys reduce and sells increase the cash balance.
	TradesMoveCash bool  `db:"trades_move_cash" json:"tradesMoveCash"`
	Archived       bool  `db:"archived" json:"archived"`
	SortOrder      int64 `db:"sort_order" json:"sortOrder"`
	// ShareBps is the ownership share; stored amounts are always 100%.
	ShareBps    int64           `db:"share_bps" json:"shareBps"`
	SharedWith  *string         `db:"shared_with" json:"sharedWith"`
	Institution *InstitutionRef `json:"institution"`
	// Balance is the latest known balance in the account currency.
	Balance int64 `json:"balance"`
	// CashBalance is Balance without the value of holdings.
	CashBalance int64            `json:"cashBalance"`
	Holdings    *AccountHoldings `json:"holdings"`
	// ShareBalance is Balance at the ownership share.
	ShareBalance    int64   `json:"shareBalance"`
	LastBookingDate *string `json:"lastBookingDate"`
	LastImportAt    *int64  `json:"lastImportAt"`
	// LastCheckedAt is when the user last confirmed there is nothing new to import.
	LastCheckedAt *int64 `json:"lastCheckedAt"`
}

// AccountFields is an account as the change log keeps it.
func AccountFields(a model.Account) audit.Snapshot {
	return audit.Pick(a, "name", "type", "currency", "iban", "institutionId", "contractNumber", "websiteUrl", "depositIban",
		"openingBalance", "openingDate", "noticeMonths", "freeWithdrawal", "freeWithdrawalPeriod", "fillFromTransfers",
		"tradesMoveCash", "archived", "sortOrder", "shareBps", "sharedWith")
}

func toViews(ctx context.Context, userID, accountID, today string) ([]AccountView, error) {
	if today == "" {
		today = clock.Today()
	}
	only, args := "", []any{userID}
	if accountID != "" {
		only, args = " AND account_id = ?", append(args, accountID)
	}
	type latest struct {
		ID      string  `db:"account_id"`
		Booking *string `db:"d"`
	}
	bookings, err := db.All[latest](ctx, "SELECT account_id, max(booking_date) AS d FROM transactions WHERE user_id = ?"+only+" GROUP BY account_id", args...)
	if err != nil {
		return nil, err
	}
	lastBooking := map[string]*string{}
	for _, r := range bookings {
		lastBooking[r.ID] = r.Booking
	}
	type imported struct {
		ID string      `db:"account_id"`
		At *db.Instant `db:"t"`
	}
	imports, err := db.All[imported](ctx, "SELECT account_id, max(created_at) AS t FROM imports WHERE user_id = ?"+only+" GROUP BY account_id", args...)
	if err != nil {
		return nil, err
	}
	lastImport := map[string]*int64{}
	for _, r := range imports {
		lastImport[r.ID] = millis(r.At)
	}

	type row struct {
		AccountView
		CheckedAt              *db.Instant `db:"checked_at"`
		InstitutionID          *string     `db:"institution_id"`
		InstitutionName        *string     `db:"institution_name"`
		InstitutionColor       *string     `db:"institution_color"`
		InstitutionLogoVersion *string     `db:"institution_logo_version"`
		InstitutionWebsiteURL  *string     `db:"institution_website_url"`
	}
	where, args := "a.user_id = ?", []any{userID}
	if accountID != "" {
		where, args = where+" AND a.id = ?", append(args, accountID)
	}
	rows, err := db.All[row](ctx, "SELECT "+db.Cols[AccountView]("a")+`, a.checked_at, i.id AS institution_id, i.name AS institution_name,
		i.color AS institution_color, i.logo_version AS institution_logo_version, i.website_url AS institution_website_url
		FROM accounts a LEFT JOIN institutions i ON i.id = a.institution_id WHERE `+where+" ORDER BY a.sort_order, a.name, a.id", args...)
	if err != nil {
		return nil, err
	}
	list := make([]balances.Account, len(rows))
	for i, r := range rows {
		list[i] = balances.Account{ID: r.ID, OpeningBalance: r.OpeningBalance, OpeningDate: r.OpeningDate, TradesMoveCash: r.TradesMoveCash}
	}
	values, err := balances.CurrentValues(ctx, userID, list, today)
	if err != nil {
		return nil, err
	}
	out := make([]AccountView, len(rows))
	for i, r := range rows {
		a, v := r.AccountView, values[r.ID]
		if r.InstitutionID != nil {
			a.Institution = &InstitutionRef{*r.InstitutionID, str(r.InstitutionName), r.InstitutionColor, r.InstitutionLogoVersion, r.InstitutionWebsiteURL}
		}
		a.Balance, a.CashBalance = v.Total, v.Cash
		if v.Holdings != nil {
			a.Holdings = &AccountHoldings{v.Holdings.Value, v.Holdings.Cost, v.Holdings.Estimated}
		}
		a.ShareBalance = money.ShareOf(v.Total, a.ShareBps)
		a.LastBookingDate, a.LastImportAt, a.LastCheckedAt = lastBooking[a.ID], lastImport[a.ID], millis(r.CheckedAt)
		out[i] = a
	}
	return out, nil
}

func millis(t *db.Instant) *int64 {
	if t == nil {
		return nil
	}
	ms := int64(*t)
	return &ms
}

type AccountName struct {
	ID       string `db:"id" json:"id"`
	Name     string `db:"name" json:"name"`
	Archived bool   `db:"archived" json:"archived"`
}

// ListAccountNames lists the accounts in their display order without balances, for pickers.
func ListAccountNames(ctx context.Context, userID string) ([]AccountName, error) {
	return db.All[AccountName](ctx, "SELECT id, name, archived FROM accounts WHERE user_id = ? ORDER BY archived, sort_order, name, id", userID)
}

// ListAccounts values the accounts as of today ("" for the current date).
func ListAccounts(ctx context.Context, userID, today string) ([]AccountView, error) {
	return toViews(ctx, userID, "", today)
}

func GetAccount(ctx context.Context, userID, id, today string) (*AccountView, error) {
	if id == "" {
		return nil, errs.NotFound("Account")
	}
	list, err := toViews(ctx, userID, id, today)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errs.NotFound("Account")
	}
	return &list[0], nil
}

func assertInstitutionOwned(ctx context.Context, userID string, institutionID *string) error {
	if institutionID == nil {
		return nil
	}
	found, err := db.First[string](ctx, "SELECT id FROM institutions WHERE user_id = ? AND id = ? LIMIT 1", userID, *institutionID)
	if err == nil && found == nil {
		err = errs.ForField(errs.Invalid, "Unknown bank or provider.", "institutionId")
	}
	return err
}

func ibanTaken() error {
	return errs.ForField(errs.Conflict, "Another account already uses this IBAN.", "iban")
}

func otherAccount(ctx context.Context, userID, condition, value, exceptID string) (bool, error) {
	found, err := db.First[string](ctx, "SELECT id FROM accounts WHERE user_id = ? AND "+condition+" AND id <> ? LIMIT 1", userID, value, exceptID)
	return found != nil, err
}

func assertIBANFree(ctx context.Context, userID string, iban *string, exceptID string) error {
	if iban == nil {
		return nil
	}
	clash, err := otherAccount(ctx, userID, "iban = ?", *iban, exceptID)
	if err != nil {
		return err
	}
	if clash {
		return ibanTaken()
	}
	// The other direction of assertTopUpIBANFree: an IBAN another account is
	// topped up through cannot become this account's own.
	clash, err = otherAccount(ctx, userID, "deposit_iban = ? AND type <> 'pillar_3a'", *iban, exceptID)
	if err == nil && clash {
		err = errs.ForField(errs.Conflict, "Another account is topped up through this IBAN.", "iban")
	}
	return err
}

// assertTopUpIBANFree: a top-up IBAN must not be the IBAN of another account, a
// payment to it would then name two accounts. Pillar 3a deposit IBANs are
// exempt: they never name an account.
func assertTopUpIBANFree(ctx context.Context, userID, accountType string, iban *string, exceptID string) error {
	if accountType == "pillar_3a" || iban == nil {
		return nil
	}
	clash, err := otherAccount(ctx, userID, "iban = ?", *iban, exceptID)
	if err == nil && clash {
		err = errs.ForField(errs.Conflict, "This is the IBAN of another of your accounts.", "depositIban")
	}
	return err
}

// mapIBANViolation: the check in the transaction is the friendly path, the
// unique index on (user, iban) the backstop when two writes race.
func mapIBANViolation(err error, iban *string) error {
	if iban != nil && errs.IsUniqueViolation(err) {
		return ibanTaken()
	}
	return err
}

func (in AccountInput) values() db.Values {
	v := db.Values{"institution_id": in.InstitutionID, "name": in.Name, "type": in.Type, "currency": in.Currency, "iban": in.IBAN,
		"opening_balance": in.OpeningBalance, "opening_date": in.OpeningDate, "shared_with": in.SharedWith,
		"contract_number": in.ContractNumber, "notice_months": in.NoticeMonths, "free_withdrawal": in.FreeWithdrawal,
		"free_withdrawal_period": in.FreeWithdrawalPeriod}
	if in.ShareBps != 0 {
		v["share_bps"] = in.ShareBps
	}
	return v
}

func exists(ctx context.Context, q string, args ...any) (bool, error) {
	found, err := db.First[string](ctx, q+" LIMIT 1", args...)
	return found != nil, err
}

func CreateAccount(ctx context.Context, userID string, in AccountInput) (*AccountView, error) {
	id, err := db.TxValue(ctx, locks.Ledger(userID), func(ctx context.Context) (string, error) {
		if err := assertInstitutionOwned(ctx, userID, in.InstitutionID); err != nil {
			return "", err
		}
		if err := assertIBANFree(ctx, userID, in.IBAN, ""); err != nil {
			return "", err
		}
		if err := assertTopUpIBANFree(ctx, userID, in.Type, in.DepositIBAN.Value, ""); err != nil {
			return "", err
		}
		var sortOrder int64
		if in.SortOrder != nil {
			sortOrder = *in.SortOrder
		} else {
			last, err := db.Value[*int64](ctx, "SELECT max(sort_order) FROM accounts WHERE user_id = ?", userID)
			if err != nil {
				return "", err
			}
			if last != nil {
				sortOrder = *last + 1
			}
		}
		fill := in.FillFromTransfers != nil && *in.FillFromTransfers
		v := in.values()
		v["user_id"], v["sort_order"] = userID, sortOrder
		v["opening_balance"] = EnteredBalance(in.Type, in.OpeningBalance)
		v["website_url"], v["deposit_iban"] = in.WebsiteURL.Value, in.DepositIBAN.Value
		v["fill_from_transfers"] = fill && in.Type != "pillar_3a"
		v["trades_move_cash"] = in.TradesMoveCash && in.Type == "investment"
		id, err := db.Insert(ctx, "accounts", v)
		if err != nil {
			return "", err
		}
		// Transfers other accounts already show to this account's IBAN or top-up
		// IBAN pair with its rows, or become mirrors when it is filled from transfers.
		if in.Type != "pillar_3a" && (fill || in.DepositIBAN.Value != nil) {
			if _, err := transfers.LinkTransfersInTx(ctx, userID, transfers.LinkScope{TargetAccountID: id}); err != nil {
				return "", err
			}
		}
		row, err := findAccountRow(ctx, userID, id)
		if err != nil {
			return "", err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "account.create", EntityID: id, Summary: &row.Name, After: AccountFields(*row)})
		return id, err
	})
	if err != nil {
		return nil, mapIBANViolation(err, in.IBAN)
	}
	return GetAccount(ctx, userID, id, "")
}

func equal(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

// topUpOf is the top-up IBAN payments from other accounts can name.
func topUpOf(accountType string, depositIBAN *string) *string {
	if accountType == "pillar_3a" {
		return nil
	}
	return depositIBAN
}

// updateAccountInTx is the body of UpdateAccount's transaction, so the checks
// and the writes are one unit.
func updateAccountInTx(ctx context.Context, userID, id string, in AccountInput) error {
	current, err := findAccountRow(ctx, userID, id)
	if err != nil {
		return err
	}
	// Posted back unchanged it stays as stored, so a change of type flips nothing.
	if in.OpeningBalance != current.OpeningBalance {
		in.OpeningBalance = EnteredBalance(in.Type, in.OpeningBalance)
	}
	// A client that does not know the top-up IBAN did not send it: keep the stored one.
	depositIBAN := in.DepositIBAN.Value
	if !in.DepositIBAN.Set && current.Type != "pillar_3a" {
		depositIBAN = current.DepositIBAN
	}
	audited := AccountFields(*current)
	if err := assertInstitutionOwned(ctx, userID, in.InstitutionID); err != nil {
		return err
	}
	if err := assertIBANFree(ctx, userID, in.IBAN, id); err != nil {
		return err
	}
	if err := assertTopUpIBANFree(ctx, userID, in.Type, depositIBAN, id); err != nil {
		return err
	}

	references, err := db.All[*string](ctx, "SELECT deposit_reference FROM portfolios WHERE user_id = ? AND account_id = ?", userID, id)
	if err != nil {
		return err
	}
	if in.Type != "pillar_3a" && len(references) > 0 {
		return errs.ForField(errs.Conflict, "The type cannot change while the account has portfolios.", "type")
	}
	if in.Type != "pension" || in.Currency != pensionCurrency {
		certificate, err := exists(ctx, "SELECT id FROM pension_certificates WHERE user_id = ? AND account_id = ?", userID, id)
		if err != nil {
			return err
		}
		if certificate {
			field := "currency"
			if in.Type != "pension" {
				field = "type"
			}
			return errs.ForField(errs.Conflict, "The "+field+" cannot change while the account has pension certificates.", field)
		}
	}
	if in.Currency != current.Currency || !isGoalAccountType(in.Type) {
		goal, err := exists(ctx, "SELECT id FROM savings_goals WHERE user_id = ? AND account_id = ?", userID, id)
		if err != nil {
			return err
		}
		if goal {
			field := "type"
			if isGoalAccountType(in.Type) {
				field = "currency"
			}
			return errs.ForField(errs.Conflict, "The "+field+" cannot change while the account has savings goals.", field)
		}
	}
	if !equal(depositIBAN, current.DepositIBAN) {
		for _, ref := range references {
			if err := pillar3a.AssertReferenceFits(depositIBAN, ref); err != nil {
				if errs.As(err) != nil {
					return errs.ForField(errs.Invalid, "A portfolio reference no longer fits the new deposit IBAN.", "depositIban")
				}
				return err
			}
		}
	}

	if in.Currency != current.Currency {
		used := len(references) > 0 ||
			// The same non-zero opening balance would silently turn into another currency.
			current.OpeningBalance != 0 && in.OpeningBalance == current.OpeningBalance
		for _, table := range []string{"transactions", "balance_snapshots", "trades"} {
			if used {
				break
			}
			if used, err = exists(ctx, "SELECT id FROM "+table+" WHERE account_id = ?", id); err != nil {
				return err
			}
		}
		if used {
			return errs.ForField(errs.Conflict, "The currency cannot change while the account has payments, balances, trades, portfolio values or an opening balance. Set the opening balance to zero first.", "currency")
		}
	}

	hasTrades, err := exists(ctx, "SELECT id FROM trades WHERE account_id = ?", id)
	if err != nil {
		return err
	}
	fill := current.FillFromTransfers
	if in.FillFromTransfers != nil {
		fill = *in.FillFromTransfers
	}
	fill = fill && in.Type != "pillar_3a" && len(references) == 0
	if current.FillFromTransfers && in.FillFromTransfers != nil && !*in.FillFromTransfers && !in.ConfirmRemoveMirrors {
		mirrors, err := transfers.CountMirrors(ctx, userID, id)
		if err != nil {
			return err
		}
		if mirrors > 0 {
			return errs.ForField(errs.Invalid, "Turning this off deletes the payments Kept created from transfers. Confirm to continue.", "fillFromTransfers")
		}
	}
	tradesMoveCash := in.TradesMoveCash && (in.Type == "investment" || hasTrades)
	if tradesMoveCash && !current.TradesMoveCash {
		statements, err := exists(ctx, "SELECT id FROM transactions WHERE user_id = ? AND account_id = ? AND source = 'import'", userID, id)
		if err != nil {
			return err
		}
		if statements {
			return errs.ForField(errs.Invalid, "This account has imported statement payments, which already contain the trades. Turning this on would count them twice.", "tradesMoveCash")
		}
	}
	ibanChanged := !equal(in.IBAN, current.IBAN)
	addressChanged := ibanChanged || !equal(topUpOf(in.Type, depositIBAN), topUpOf(current.Type, current.DepositIBAN))

	v := in.values()
	v["deposit_iban"], v["fill_from_transfers"], v["trades_move_cash"] = depositIBAN, fill, tradesMoveCash
	v["sort_order"] = current.SortOrder
	if in.SortOrder != nil {
		v["sort_order"] = *in.SortOrder
	}
	if in.WebsiteURL.Set {
		v["website_url"] = in.WebsiteURL.Value
	}
	if _, err := db.Update(ctx, "accounts", v, "user_id = ? AND id = ?", userID, id); err != nil {
		return err
	}
	if current.FillFromTransfers && !fill {
		if _, err := transfers.RemoveMirrors(ctx, userID, id); err != nil {
			return err
		}
	}
	if ibanChanged || in.Name != current.Name {
		// Mirrors created from this account's rows name it as their counterparty.
		if _, err := db.Update(ctx, "transactions", db.Values{"counterparty_name": in.Name, "counterparty_iban": in.IBAN},
			"user_id = ? AND source = 'mirror' AND mirror_of_id IN (SELECT id FROM transactions WHERE account_id = ?)", userID, id); err != nil {
			return err
		}
	}
	// Links that depended on the old IBAN go before the new one links anything.
	if addressChanged {
		if _, err := transfers.RevalidateLinks(ctx, userID, id); err != nil {
			return err
		}
	}
	if fill && !current.FillFromTransfers || addressChanged && (in.IBAN != nil || topUpOf(in.Type, depositIBAN) != nil) {
		if _, err := transfers.LinkTransfersInTx(ctx, userID, transfers.LinkScope{TargetAccountID: id}); err != nil {
			return err
		}
	}
	changed, err := findAccountRow(ctx, userID, id)
	if err != nil {
		return err
	}
	return audit.RecordUpdate(ctx, audit.Entry{UserID: userID, Action: "account.update", EntityID: id, Summary: &changed.Name},
		audited, AccountFields(*changed))
}

func UpdateAccount(ctx context.Context, userID, id string, in AccountInput) (*AccountView, error) {
	err := db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		return updateAccountInTx(ctx, userID, id, in)
	})
	if err != nil {
		return nil, mapIBANViolation(err, in.IBAN)
	}
	return GetAccount(ctx, userID, id, "")
}

func SetAccountArchived(ctx context.Context, userID, id string, archived bool) (*AccountView, error) {
	if _, err := GetAccount(ctx, userID, id, ""); err != nil {
		return nil, err
	}
	// Under the ledger lock so an import (which refuses an archived account) and
	// the archive are ordered.
	err := db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		before, err := findAccountRow(ctx, userID, id)
		if err != nil {
			return err
		}
		var at any
		if archived {
			at = clock.Now()
		}
		if _, err := db.Update(ctx, "accounts", db.Values{"archived": archived, "archived_at": at}, "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		if before.Archived == archived {
			return nil
		}
		action := "account.unarchive"
		if archived {
			action = "account.archive"
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: action, EntityID: id, Summary: &before.Name,
			Before: audit.Snapshot{"archived": before.Archived}, After: audit.Snapshot{"archived": archived}})
		return err
	})
	if err != nil {
		return nil, err
	}
	return GetAccount(ctx, userID, id, "")
}

// MarkAccountChecked records that the user looked and there is nothing new to
// import, which quiets the "not imported for a while" warnings like an import does.
func MarkAccountChecked(ctx context.Context, userID, id string, now db.Instant) (*AccountView, error) {
	err := db.Tx(ctx, func(ctx context.Context) error {
		before, err := findAccountRow(ctx, userID, id)
		if err != nil {
			return err
		}
		if before.Archived {
			return errs.New(errs.Invalid, "An archived account is not checked for imports. Restore it first.")
		}
		if _, err := db.Update(ctx, "accounts", db.Values{"checked_at": now}, "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		_, err = audit.Record(ctx, audit.Entry{UserID: userID, Action: "account.check", EntityID: id, Summary: &before.Name})
		return err
	})
	if err != nil {
		return nil, err
	}
	return GetAccount(ctx, userID, id, "")
}

func ArchiveAccount(ctx context.Context, userID, id string) (*AccountView, error) {
	return SetAccountArchived(ctx, userID, id, true)
}

func UnarchiveAccount(ctx context.Context, userID, id string) (*AccountView, error) {
	return SetAccountArchived(ctx, userID, id, false)
}

// DeleteAccount deletes for good; transactions, imports, snapshots and the CSV
// profile cascade.
func DeleteAccount(ctx context.Context, userID, id string) error {
	if _, err := GetAccount(ctx, userID, id, ""); err != nil {
		return err
	}
	// Under the ledger lock: everything that writes rows for the account holds it
	// while it checks the account, so none can be mid-write when the account goes.
	return db.TxLock(ctx, locks.Ledger(userID), func(ctx context.Context) error {
		before, err := findAccountRow(ctx, userID, id)
		if err != nil {
			return err
		}
		count, err := db.Value[int64](ctx, "SELECT count(*) FROM transactions WHERE user_id = ? AND account_id = ?", userID, id)
		if err != nil {
			return err
		}
		billIDs, err := billsAllocatedIn(ctx, userID, "t.account_id = ?", id)
		if err != nil {
			return err
		}
		// The foreign key clears the account a bill expected; the log says so.
		type bill struct {
			ID            string  `db:"id"`
			CreditorName  *string `db:"creditor_name"`
			InvoiceNumber *string `db:"invoice_number"`
		}
		expecting, err := db.All[bill](ctx, "SELECT id, creditor_name, invoice_number FROM bills WHERE user_id = ? AND expected_account_id = ? ORDER BY id", userID, id)
		if err != nil {
			return err
		}
		if err := goals.DeleteGoalsOfAccountInTx(ctx, userID, id); err != nil {
			return err
		}
		if _, err := db.Delete(ctx, "accounts", "user_id = ? AND id = ?", userID, id); err != nil {
			return err
		}
		snapshot := AccountFields(*before)
		snapshot["transactionCount"] = count
		if _, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: "account.delete", EntityID: id, Summary: &before.Name, Before: snapshot}); err != nil {
			return err
		}
		for _, b := range expecting {
			summary := b.CreditorName
			if summary == nil {
				summary = b.InvoiceNumber
			}
			if _, err := audit.Record(ctx, audit.Entry{UserID: userID, Action: "bill.update", EntityID: b.ID, Summary: summary,
				Before: audit.Snapshot{"expectedAccountId": id}, After: audit.Snapshot{"expectedAccountId": nil}}); err != nil {
				return err
			}
		}
		announceBills(ctx, userID, billIDs)
		return nil
	})
}
