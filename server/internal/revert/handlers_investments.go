package revert

import (
	"github.com/OrellBuehler/kept/server/internal/audit"
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/investments"
	"github.com/OrellBuehler/kept/server/internal/model"
)

// --- trades ---------------------------------------------------------------

func tradeState(t investments.TradeRecord) *state {
	fields := investments.TradeFields(t.Row)
	fields["securityCurrency"] = t.SecurityCurrency
	return &state{t.Row.ID, fields, investments.DeletedTrade(t), audit.DatedSummary(t.SecurityName, t.Row.Date)}
}

var tradeEntity = entity{
	what: "The trade",
	find: func(c *revertCtx) (*state, error) {
		found, err := investments.FindTrade(c, c.userID, c.entry.EntityID)
		if err != nil || found == nil {
			return nil, err
		}
		return tradeState(*found), nil
	},
	remove: func(c *revertCtx, current *state) error {
		_, err := investments.DeleteTradeInTx(c, c.userID, current.id)
		return err
	},
	update: func(c *revertCtx, current *state, values *Snapshot) (*state, error) {
		// Recorded by an edit that moved the trade to another security.
		if values.has("securityCurrency") {
			security, err := findSecurity(c, c.userID, values.str("securityId"))
			if err != nil {
				return nil, err
			}
			if security != nil && security.Currency != values.str("securityCurrency") {
				return nil, conflict("The currency of the security changed since.")
			}
		}
		input, err := into[investments.TradeInput](values.over(current.fields))
		if err != nil {
			return nil, err
		}
		_, after, err := investments.UpdateTradeInTx(c, c.userID, current.id, input)
		if err != nil {
			return nil, err
		}
		return tradeState(after), nil
	},
	restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
		security, err := findSecurity(c, c.userID, saved.str("securityId"))
		if err != nil {
			return nil, err
		}
		if security == nil {
			return nil, conflict("The security no longer exists. Undo its deletion first.")
		}
		currency, err := accountCurrency(c, c.userID, saved.str("accountId"))
		if err != nil {
			return nil, err
		}
		if currency == nil {
			return nil, conflict("The account no longer exists.")
		}
		if *currency != saved.str("currency") || security.Currency != saved.str("securityCurrency") {
			return nil, conflict("The currency of the account or the security changed since.")
		}
		input, err := into[investments.TradeInput](saved.values())
		if err != nil {
			return nil, err
		}
		kept := investments.KeptTrade{ID: c.entry.EntityID}
		if v, ok := saved.Get("createdAt").(int64); ok {
			kept.CreatedAt = new(db.Instant(v))
		}
		if v, ok := saved.Get("seq").(int64); ok {
			kept.Seq = &v
		}
		created, err := investments.CreateTradeInTx(c, c.userID, saved.str("accountId"), input, kept)
		if err != nil {
			return nil, err
		}
		return tradeState(created), nil
	},
}

func accountCurrency(c *revertCtx, userID, id string) (*string, error) {
	return db.First[string](c, "SELECT currency FROM accounts WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
}

// --- securities -----------------------------------------------------------

func findSecurity(c *revertCtx, userID, id string) (*model.Security, error) {
	return db.First[model.Security](c, "SELECT "+db.Cols[model.Security]("")+" FROM securities WHERE user_id = ? AND id = ? LIMIT 1", userID, id)
}

func securityState(c *revertCtx, id string) (*state, error) {
	row, err := findSecurity(c, c.userID, id)
	if err != nil || row == nil {
		return nil, err
	}
	fields := investments.SecurityFields(investments.SecurityView{ID: row.ID, Name: row.Name, Kind: row.Kind, Isin: row.Isin, Symbol: row.Symbol, Currency: row.Currency})
	return &state{row.ID, fields, investments.DeletedSecurity(*row, []investments.ManualPrice{}), &row.Name}, nil
}

var securityEntity = entity{
	what: "The security",
	find: func(c *revertCtx) (*state, error) { return securityState(c, c.entry.EntityID) },
	remove: func(c *revertCtx, current *state) error {
		prices, err := investments.ManualPrices(c, c.userID, current.id)
		if err != nil {
			return err
		}
		if len(prices) > 0 {
			return conflict("Prices were entered for this security after it was created. Undo those first.")
		}
		_, _, err = investments.DeleteSecurityInTx(c, c.userID, current.id)
		return err
	},
	update: func(c *revertCtx, current *state, values *Snapshot) (*state, error) {
		input, err := into[investments.SecurityInput](values.over(current.fields))
		if err != nil {
			return nil, err
		}
		if _, _, err := investments.UpdateSecurityInTx(c, c.userID, current.id, input); err != nil {
			return nil, err
		}
		return securityState(c, current.id)
	},
	restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
		input, err := into[investments.SecurityInput](saved.values())
		if err != nil {
			return nil, err
		}
		v := db.Values{"id": c.entry.EntityID, "user_id": c.userID, "name": input.Name, "kind": input.Kind, "isin": input.Isin, "symbol": input.Symbol, "currency": input.Currency}
		keep(v, saved, "createdAt")
		if _, err := db.Insert(c, "securities", v); err != nil {
			return nil, err
		}
		prices, err := into[[]investments.ManualPrice](saved.Get("prices"))
		if err != nil {
			return nil, err
		}
		for _, p := range prices {
			if _, err := db.Insert(c, "security_prices", db.Values{"id": p.ID, "date": p.Date, "price": p.Price,
				"user_id": c.userID, "security_id": c.entry.EntityID, "source": "manual"}); err != nil {
				return nil, err
			}
		}
		return securityState(c, c.entry.EntityID)
	},
}

// --- prices entered by hand -----------------------------------------------

func priceState(c *revertCtx, id string) (*state, error) {
	p, err := investments.FindManualPrice(c, c.userID, id)
	if err != nil || p == nil {
		return nil, err
	}
	fields := investments.PriceFields(investments.PriceView{SecurityID: p.SecurityID, Date: p.Date, Price: p.Price})
	fields["currency"] = p.Currency
	deleted := audit.Object(fields)
	deleted["createdAt"] = p.CreatedAt.Ms()
	return &state{p.ID, fields, deleted, audit.DatedSummary(p.SecurityName, p.Date)}, nil
}

var priceEntity = entity{
	what: "The price",
	find: func(c *revertCtx) (*state, error) { return priceState(c, c.entry.EntityID) },
	remove: func(c *revertCtx, current *state) error {
		_, err := db.Delete(c, "security_prices", "user_id = ? AND id = ?", c.userID, current.id)
		return err
	},
	update: func(c *revertCtx, current *state, values *Snapshot) (*state, error) {
		if _, err := db.Update(c, "security_prices", present(values, map[string]string{"price": "price"}), "user_id = ? AND id = ?", c.userID, current.id); err != nil {
			return nil, err
		}
		return priceState(c, current.id)
	},
	restore: func(c *revertCtx, saved *Snapshot) (*state, error) {
		securityID := saved.str("securityId")
		security, err := findSecurity(c, c.userID, securityID)
		if err != nil {
			return nil, err
		}
		if security == nil {
			return nil, conflict("The security no longer exists. Undo its deletion first.")
		}
		if security.Currency != saved.str("currency") {
			return nil, conflict("The security is priced in another currency now.")
		}
		taken, err := investments.ManualPrices(c, c.userID, securityID)
		if err != nil {
			return nil, err
		}
		for _, p := range taken {
			if p.Date == saved.str("date") {
				return nil, conflict("A price was entered for this date again since.")
			}
		}
		v := db.Values{"id": c.entry.EntityID, "user_id": c.userID, "security_id": securityID, "date": saved.str("date"), "price": saved.num("price"), "source": "manual"}
		keep(v, saved, "createdAt")
		if _, err := db.Insert(c, "security_prices", v); err != nil {
			return nil, err
		}
		return priceState(c, c.entry.EntityID)
	},
}
