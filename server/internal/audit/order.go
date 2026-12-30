package audit

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/jsonx"
)

// The change log lists the fields of an entry in the order they are stored in,
// which is the order a person meets them in on the form. Keyed by entity type
// and, for objects inside a snapshot, the field they are in.
var fieldOrder = func() map[string]map[string]int {
	out := map[string]map[string]int{}
	for name, fields := range map[string]string{
		"account":                "name type currency iban institutionId contractNumber websiteUrl depositIban openingBalance openingDate noticeMonths freeWithdrawal freeWithdrawalPeriod fillFromTransfers tradesMoveCash archived sortOrder shareBps sharedWith transactionCount",
		"allocation":             "billId transactionId amount origin createdAt dismissedPair",
		"bill":                   "kind creditorName creditorIban creditorStreet creditorHouseNumber creditorPostalCode creditorTown creditorCountry amount currency issueDate dueDate reference referenceType message invoiceNumber cancelled documentId expectedAccountId notes taxYear externalSource externalRef externalUrl extraction createdAt allocations dismissals fileItems",
		"api_token":              "name prefix scopes categoryIds accountIds hiddenFields expiresAt",
		"bill.allocations":       "id billId transactionId amount origin createdAt",
		"bill.dismissals":        "id billId transactionId",
		"bill.extraction":        "source warnings",
		"bill.fileItems":         "id paymentFileId billId amount currency executionDate endToEndId",
		"budget":                 "categoryId currency amount period createdAt",
		"category":               "name parentId kind color icon createdAt childIds transactionIds splitIds rules budgets deductionMappings",
		"category.budgets":       "id currency amount period createdAt",
		"category.rules":         "id categoryId priority counterpartyContains descriptionContains counterpartyIban amountSign seq createdAt",
		"category_rule":          "categoryId priority counterpartyContains descriptionContains counterpartyIban amountSign seq createdAt categorized byCategory",
		"csv_profile":            "accountId name profile",
		"external_link":          "source label url linkedType linkedId",
		"forecast_setting":       "threshold defaultPayment currency",
		"health_cost":            "personId provider treatmentDate amount billId coverage payer submittedOn franchisePart coPayment notCovered refundTransactionId refunded note createdAt",
		"health_person":          "name birthYear franchises createdAt",
		"import":                 "accountId format fileName statementFrom statementTo newCount duplicateCount replacedManual removedTransactions restoredManual",
		"institution":            "name bic color websiteUrl logoVersion",
		"integration":            "syncEnabled allowInsecureTls billSource fieldMapping addressChanged tokenChanged documentsReset webhookSecretRotated",
		"integration.billSource": "kind id label",
		"mcp_connection":         "name scopes categoryIds accountIds hiddenFields expiresAt",
		"match_dismissal":        "billId transactionId",
		"notification_setting":   "billDueEnabled billDueDays billOverdueEnabled budgetEnabled budgetPercent staleImportEnabled staleImportDays lowBalanceEnabled pillar3aEnabled cancelByEnabled cancelByDays",
		"payment_file":           "accountId messageId executionDate debtorName count createdAt items",
		"payment_file.items":     "id billId amount currency executionDate endToEndId",
		"pension_certificate":    "accountId asOf savings projected interestBps yearlyPension maxBuyIn homeWithdrawal early createdAt",
		"pension_profile":        "birthMonth ahvSource ahvIncome ahvMissingYears ahvMonthly monthlySpending canton married",
		"pillar3a_contribution":  "portfolioId transactionId date amount kind note gapYears createdAt",
		"pillar3a_year":          "deduction earnedIncome",
		"planned_item":           "accountId date amount currency label",
		"portfolio":              "accountId name number strategy depositReference openedOn closedOn closeReason sortOrder createdAt",
		"portfolio_value":        "portfolioId date amount gain gainBps note createdAt",
		"receipt":                "transactionId documentId fileName createdAt",
		"preference":             "ibanDisplay blurAmounts locale defaultCurrency pageSize investmentCashLiquid",
		"recurring_series":       "name cadence amount currency cancelBy status",
		"savings_goal":           "accountId name currency target targetDate seq createdAt",
		"security":               "name kind isin symbol currency createdAt prices",
		"security.prices":        "id date price",
		"security_price":         "securityId date price currency createdAt",
		"snapshot":               "accountId date amount note currency",
		"tax_credit":             "year bookingDate amount reference description currency",
		"tax_year":               "year authority currency assessedTotal notes statementLines",
		"trade":                  "accountId securityId date side quantity splitNew splitOld price fees amount note currency securityCurrency createdAt seq",
		"transaction":            "accountId source currency bookingDate valueDate amount counterpartyName counterpartyIban description reference note categorized categoryId taxYear deductionYear createdAt allocations parts byCategory deductionExcluded",
		"transaction.split":      "parts ofAmount currency",
		"transfer":               "outTransactionId inTransactionId fromAccountId toAccountId status method",
	} {
		rank := map[string]int{}
		for i, f := range strings.Fields(fields) {
			rank[f] = i + 1
		}
		out[name] = rank
	}
	return out
}()

// ordered gives the maps of a snapshot their field order; other fields follow by name.
func ordered(name string, v any) any {
	switch v := v.(type) {
	case map[string]any:
		rank := fieldOrder[name]
		place := func(k string) int {
			if r, ok := rank[k]; ok {
				return r
			}
			return len(rank) + 1
		}
		keys := slices.SortedFunc(maps.Keys(v), func(a, b string) int {
			return cmp.Or(cmp.Compare(place(a), place(b)), strings.Compare(a, b))
		})
		out := make(jsonx.Object, 0, len(keys))
		for _, k := range keys {
			out = append(out, jsonx.Member{Key: k, Value: ordered(name+"."+k, v[k])})
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = ordered(name, v[i])
		}
		return out
	case []Snapshot:
		out := make([]any, len(v))
		for i := range v {
			out[i] = ordered(name, v[i])
		}
		return out
	}
	return v
}
