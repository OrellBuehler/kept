package invest

import (
	"errors"
	"log"
	"math"
	"slices"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/holdings"
	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/js"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/visibility"
	"github.com/OrellBuehler/kept/server/internal/web"
)

var securityFields = []string{"name", "kind", "isin", "symbol", "currency"}

type tradeAccount struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

func loadInvestments(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	query := e.URL.Query()
	securityID, all := query.Get("prices"), query.Get("all")
	if securityID != "" {
		securityID = js.Trim(securityID)
		if securityID == "" || js.Len(securityID) > 64 {
			return web.Error(404, "Not found")
		}
	}
	if all != "" && all != "1" {
		return web.Error(404, "Not found")
	}
	settings, err := investments.GetMarketDataSettings(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	overview, err := holdings.InvestmentsOverview(e.Ctx, user.ID, clock.Today(), visibility.Unrestricted)
	if err != nil {
		return nil, err
	}
	var holding []string
	for _, s := range overview.Securities {
		for _, p := range s.Positions {
			holding = append(holding, p.AccountID)
		}
	}
	securities, err := investments.ListSecurities(e.Ctx, user.ID)
	if err != nil {
		return nil, err
	}
	accounts, err := ledger.ListAccounts(e.Ctx, user.ID, "")
	if err != nil {
		return nil, err
	}
	tradeAccounts := []tradeAccount{}
	for _, a := range accounts {
		if !a.Archived && (a.Type == "investment" || slices.Contains(holding, a.ID)) {
			tradeAccounts = append(tradeAccounts, tradeAccount{a.ID, a.Name, a.Currency})
		}
	}
	var history any
	if securityID != "" {
		limit := 0
		if all == "1" {
			limit = math.MaxInt32
		}
		security, err := investments.GetSecurity(e.Ctx, user.ID, securityID)
		if err != nil {
			return nil, web.OrNotFound(err)
		}
		prices, err := investments.ListPrices(e.Ctx, user.ID, securityID, limit)
		if err != nil {
			return nil, web.OrNotFound(err)
		}
		total, err := investments.CountPrices(e.Ctx, user.ID, securityID)
		if err != nil {
			return nil, web.OrNotFound(err)
		}
		history = web.M{"security": security, "prices": prices, "total": total}
	}
	return web.M{
		"overview":      overview,
		"securities":    securities,
		"tradeAccounts": tradeAccounts,
		"marketData":    web.M{"enabled": settings.Enabled, "canLookup": settings.Enabled && investments.GetQuoteProvider() != nil},
		"priceHistory":  history,
	}, nil
}

// onSecurity is a form about an existing security: its id first, then the rest.
func onSecurity[T any](e *web.Event, s submitted, fn func(p *form.Parser) T) (string, T, error) {
	var in T
	id, err := parse(s, idField("securityId"))
	if err != nil {
		return id, in, err
	}
	if _, err := investments.GetSecurity(e.Ctx, s.userID, id); err != nil {
		return id, in, web.OrNotFound(err)
	}
	in, err = parse(s, fn)
	return id, in, err
}

func updateSecurity(e *web.Event) (any, error) {
	s, err := read(e, "updateSecurity", append([]string{"securityId"}, securityFields...)...)
	if err != nil {
		return nil, err
	}
	id, in, err := onSecurity(e, s, investments.ParseSecurity)
	if err != nil {
		return nil, err
	}
	_, err = investments.UpdateSecurity(e.Ctx, s.userID, id, in)
	return s.done(web.M{"id": id}, err)
}

func setPrice(e *web.Event) (any, error) {
	s, err := read(e, "setPrice", "securityId", "date", "price")
	if err != nil {
		return nil, err
	}
	id, in, err := onSecurity(e, s, investments.ParsePrice)
	if err != nil {
		return nil, err
	}
	_, err = investments.SetManualPrice(e.Ctx, s.userID, id, in)
	return s.done(nil, err)
}

func lookup(e *web.Event) (any, error) {
	s, err := read(e, "lookup", "q")
	if err != nil {
		return nil, err
	}
	q, err := parse(s, func(p *form.Parser) string {
		return p.Str("q").Trim().Min(2, "Enter at least 2 characters.").Max(100, "Enter at most 100 characters.").Get()
	})
	if err != nil {
		return nil, err
	}
	refuse := func(message string) (any, error) {
		return web.Refuse(s.action, form.Error("form", message), s.values)
	}
	provider := investments.GetQuoteProvider()
	if provider == nil {
		return refuse("No market data provider is available.")
	}
	// A lookup sends the search text out, so it follows the same opt-in.
	settings, err := investments.GetMarketDataSettings(e.Ctx, s.userID)
	if err != nil {
		return nil, err
	}
	if !settings.Enabled {
		return refuse("Turn on market data in Settings to look up securities. A lookup sends your search text to the provider.")
	}
	matches, err := provider.Search(e.Ctx, q)
	if err != nil {
		// The search text is never logged; only provider errors written for users are shown.
		log.Printf("security lookup failed: %s", errs.Describe(err))
		var failed *investments.ProviderError
		if errors.As(err, &failed) {
			return refuse(failed.Message)
		}
		return refuse("The lookup failed. Please try again.")
	}
	if len(matches) > 10 {
		matches = matches[:10]
	}
	return web.Done(s.action, web.M{"matches": matches}), nil
}

func init() {
	web.RegisterPage(web.Page{
		Route: "(app)/investments",
		App:   "investments",
		Load:  loadInvestments,
		Actions: map[string]web.Action{
			"createSecurity": web.FormAction("createSecurity", securityFields, investments.ParseSecurity,
				func(e *web.Event, userID string, in investments.SecurityInput) (web.M, error) {
					created, err := investments.CreateSecurity(e.Ctx, userID, in)
					return web.M{"id": created.ID}, err
				}),
			"updateSecurity": updateSecurity,
			"deleteSecurity": web.FormAction("deleteSecurity", []string{"securityId"}, idField("securityId"),
				func(e *web.Event, userID, id string) (web.M, error) {
					return web.M{"id": id}, investments.DeleteSecurity(e.Ctx, userID, id)
				}),
			"lookup":   lookup,
			"setPrice": setPrice,
			"deletePrice": web.FormAction("deletePrice", []string{"priceId"}, idField("priceId"),
				func(e *web.Event, userID, id string) (web.M, error) {
					return nil, investments.DeletePrice(e.Ctx, userID, id)
				}),
		},
	})
}
