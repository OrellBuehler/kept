package accounts

import (
	"context"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/balances"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/goals"
	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/pillar3a"
	"github.com/OrellBuehler/kept/server/internal/preferences"
	"github.com/OrellBuehler/kept/server/internal/receipts"
	"github.com/OrellBuehler/kept/server/internal/transfers"
	"github.com/OrellBuehler/kept/server/internal/web"
)

type externalLink struct {
	EntityID string `db:"entity_id" json:"-"`
	ID       string `db:"id" json:"id"`
	Label    string `db:"label" json:"label"`
	URL      string `db:"url" json:"url"`
	Source   string `db:"source" json:"source"`
}

// transactionLinks are the links the external API attached to the payments, by payment.
func transactionLinks(ctx context.Context, userID string, ids []string) (map[string][]externalLink, error) {
	out := map[string][]externalLink{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.All[externalLink](ctx, `SELECT entity_id, id, label, url, source FROM external_links
		WHERE user_id = ? AND entity_type = 'transaction' AND entity_id IN (?) ORDER BY created_at, id`, userID, ids)
	for _, r := range rows {
		out[r.EntityID] = append(out[r.EntityID], r)
	}
	return out, err
}

// focusedTransaction is the payment a `?tx=` link points at, when it is one of this account's.
func focusedTransaction(ctx context.Context, userID, accountID, id string) (*ledger.TransactionView, error) {
	if id == "" {
		return nil, nil
	}
	tx, err := ledger.GetTransaction(ctx, userID, id)
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil || tx.AccountID != accountID {
		return nil, err
	}
	return tx, nil
}

func load(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	ctx := e.Ctx
	account, err := ledger.GetAccount(ctx, user.ID, e.Params["id"], "")
	if err != nil {
		return nil, web.OrNotFound(err)
	}
	prefs, err := preferences.Get(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	query := ledger.ParseListQuery(e.URL.Query(), account.Currency, int(prefs.PageSize))
	page, err := ledger.ListTransactions(ctx, user.ID, account.ID, ledger.ListOptions{Filters: query.Filters, Page: query.Page, PageSize: query.PageSize})
	if err != nil {
		return nil, err
	}
	// ?tx=<id> (the link the external API hands out) opens that payment's sheet,
	// wherever it sits in the list.
	focused, err := focusedTransaction(ctx, user.ID, account.ID, e.Query("tx"))
	if err != nil {
		return nil, err
	}
	var shown []string
	for _, t := range page.Items {
		shown = append(shown, t.ID)
	}
	if focused != nil {
		shown = append(shown, focused.ID)
	}
	// Shown payments that move money between the user's own accounts; they cannot be split.
	exclusion, err := transfers.LoadTransferExclusion(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	ownTransferIDs := []string{}
	listed := page.Items
	if focused != nil {
		listed = append(slices.Clip(listed), *focused)
	}
	for _, t := range listed {
		if exclusion.IsTransfer(t.TransferRow()) {
			ownTransferIDs = append(ownTransferIDs, t.ID)
		}
	}
	links, err := transactionLinks(ctx, user.ID, shown)
	if err != nil {
		return nil, err
	}
	attached, err := receipts.ByPayment(ctx, user.ID, shown)
	if err != nil {
		return nil, err
	}
	trades, err := investments.ListTrades(ctx, user.ID, account.ID)
	if err != nil {
		return nil, err
	}
	portfolios, err := pillar3a.ListPortfolios(ctx, user.ID, account.ID)
	if err != nil {
		return nil, err
	}
	hasHoldings := account.Type == "investment" || len(trades) > 0
	showPortfolios := account.Type == "pillar_3a" || len(portfolios) > 0
	var values jsonx.Map[[]pillar3a.ValueView]
	for _, p := range portfolios {
		list, err := pillar3a.ListValues(ctx, user.ID, p.ID)
		if err != nil {
			return nil, err
		}
		values.Set(p.ID, list)
	}
	// Cash, holdings and portfolios are only broken out where they are in play.
	var value *balances.AccountValue
	if hasHoldings || showPortfolios {
		v, err := balances.ValueOf(ctx, user.ID, account.ID, clock.Today())
		if err != nil {
			return nil, err
		}
		value = &v
	}
	hasGoals, err := goals.AccountHasGoals(ctx, user.ID, account.ID)
	if err != nil {
		return nil, err
	}
	securities, err := investments.ListSecurities(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	institutions, err := ledger.ListInstitutions(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	names := []web.M{}
	for _, i := range institutions {
		names = append(names, web.M{"id": i.ID, "name": i.Name})
	}
	snapshots, err := ledger.ListSnapshots(ctx, user.ID, account.ID)
	if err != nil {
		return nil, err
	}
	mirrorCount, err := transfers.CountMirrors(ctx, user.ID, account.ID)
	if err != nil {
		return nil, err
	}
	fillSuggestion, err := transfers.FillSuggestion(ctx, user.ID, account.ID)
	if err != nil {
		return nil, err
	}
	needsAmount, err := transfers.ListNeedsAmount(ctx, user.ID, account.ID)
	if err != nil {
		return nil, err
	}
	categories, err := ledger.ListCategories(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	return web.M{
		"today":            clock.Today(),
		"account":          account,
		"balance":          account.Balance,
		"value":            value,
		"hasHoldings":      hasHoldings,
		"showPortfolios":   showPortfolios,
		"hasGoals":         hasGoals,
		"portfolios":       portfolios,
		"portfolioValues":  values,
		"trades":           trades,
		"securities":       securities,
		"institutions":     names,
		"transactions":     page,
		"focused":          focused,
		"ownTransferIds":   ownTransferIDs,
		"transactionLinks": links,
		"receipts":         attached,
		"snapshots":        snapshots,
		"transfers": web.M{
			// Mirrored transactions on this account, for the confirm dialog when filling is turned off.
			"mirrorCount": mirrorCount,
			// Never-imported account that is not filled yet: transfers other accounts show to its IBAN.
			"fillSuggestion": fillSuggestion,
			// FX transfers waiting for the amount this account received or paid.
			"needsAmount": needsAmount,
		},
		"categories":   categories,
		"filters":      query.Raw,
		"filterErrors": query.Errors,
	}, nil
}
