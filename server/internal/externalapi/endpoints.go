package externalapi

import (
	"github.com/OrellBuehler/kept/server/internal/db"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/preferences"
	"github.com/OrellBuehler/kept/server/internal/web"
)

const prefix = "api/external/v1/"

func register(route string, methods map[string]web.Handler) {
	web.RegisterEndpoint(web.Endpoint{Route: prefix + route, Methods: methods})
}

func get(route string, h web.Handler) { register(route, map[string]web.Handler{"GET": h}) }

func linkEndpoints(route, entity, scope, redaction string) {
	register(route+"/[id]/links", map[string]web.Handler{
		"GET": endpoint(scope, func(r *Request) (any, error) {
			id := r.Params["id"]
			if err := AssertLinkable(r.Ctx, r.UserID, entity, id, &r.Grant.Visibility); err != nil {
				return nil, err
			}
			links, err := ListLinks(r.Ctx, r.UserID, entity, id)
			return jsonx.Object{{Key: "items", Value: links}}, err
		}, "GET "+redaction),
		"POST": endpoint("links:write", func(r *Request) (any, error) {
			id := r.Params["id"]
			raw, err := readBody(r.Event)
			if err != nil {
				return nil, err
			}
			body, isObject := raw.(map[string]any)
			if !isObject {
				return nil, apiError(400, "Invalid request: "+form.Expected("object", raw, true))
			}
			p := form.ParseJSON(body)
			in := parseLink(p)
			if err := invalid(p); err != nil {
				return nil, err
			}
			if err := AssertLinkable(r.Ctx, r.UserID, entity, id, &r.Grant.Visibility); err != nil {
				return nil, err
			}
			created, err := CreateLink(r.Ctx, r.UserID, entity, id, in)
			if err != nil {
				return nil, err
			}
			status := 200
			if created.Created {
				status = 201
			}
			return plainJSON(status, created.Link), nil
		}, "POST "+redaction),
	})
}

func init() {
	get("accounts", endpoint("accounts:read", func(r *Request) (any, error) {
		p := queryParser(r.URL)
		q := ParseListQuery(p)
		if err := invalid(p); err != nil {
			return nil, err
		}
		return ListAccounts(r.Ctx, r.UserID, &r.Grant.Visibility, q)
	}, "GET /accounts"))

	get("categories", endpoint("categories:read", func(r *Request) (any, error) {
		p := queryParser(r.URL)
		q := ParseListQuery(p)
		if err := invalid(p); err != nil {
			return nil, err
		}
		return ListCategories(r.Ctx, r.UserID, &r.Grant.Visibility, q)
	}, "GET /categories"))

	get("recurring-series", endpoint("recurring:read", func(r *Request) (any, error) {
		p := queryParser(r.URL)
		q := ParseRecurringQuery(p)
		if err := invalid(p); err != nil {
			return nil, err
		}
		return ListRecurring(r.Ctx, r.UserID, &r.Grant.Visibility, q)
	}, "GET /recurring-series"))

	get("bills", endpoint("bills:read", func(r *Request) (any, error) {
		p := queryParser(r.URL)
		q := ParseBillsQuery(p)
		if err := invalid(p); err != nil {
			return nil, err
		}
		return ListBills(r.Ctx, r.UserID, q, PublicOrigin(r.URL), BillListOptions{Visibility: &r.Grant.Visibility})
	}, "GET /bills"))

	get("bills/[id]", endpoint("bills:read", func(r *Request) (any, error) {
		return GetBill(r.Ctx, r.UserID, r.Params["id"], PublicOrigin(r.URL), "")
	}, "GET /bills/[id]"))

	get("transactions", endpoint("transactions:read", func(r *Request) (any, error) {
		p := queryParser(r.URL)
		q := ParseTransactionsQuery(p)
		if err := invalid(p); err != nil {
			return nil, err
		}
		if err := AssertSortAllowed(r.Grant, q); err != nil {
			return nil, err
		}
		return ListTransactions(r.Ctx, r.UserID, &r.Grant.Visibility, q, PublicOrigin(r.URL))
	}, "GET /transactions"))

	get("transactions/[id]", endpoint("transactions:read", func(r *Request) (any, error) {
		return GetTransaction(r.Ctx, r.UserID, &r.Grant.Visibility, r.Params["id"], PublicOrigin(r.URL))
	}, "GET /transactions/[id]"))

	get("payments/upcoming", endpoint("forecast:read", func(r *Request) (any, error) {
		p := queryParser(r.URL)
		q := ParseUpcomingQuery(p)
		if err := invalid(p); err != nil {
			return nil, err
		}
		return ListUpcomingPayments(r.Ctx, r.UserID, r.Grant, q, "")
	}, "GET /payments/upcoming"))

	linkEndpoints("bills", "bill", "bills:read", "/bills/[id]/links")
	linkEndpoints("transactions", "transaction", "transactions:read", "/transactions/[id]/links")

	register("links/[linkId]", map[string]web.Handler{
		"DELETE": endpoint("links:write", func(r *Request) (any, error) {
			if err := DeleteLink(r.Ctx, r.UserID, r.Params["linkId"], &r.Grant.Visibility); err != nil {
				return nil, err
			}
			return web.NewResponse(204, "", nil), nil
		}, "DELETE /links/[linkId]"),
	})

	get("me", endpoint("", me, "GET /me"))

	// Every other path under the prefix: a JSON 404.
	fallback := endpoint("", func(*Request) (any, error) { return nil, notFound("Endpoint") }, "GET /[...rest]")
	all := map[string]web.Handler{}
	for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		all[method] = fallback
	}
	register("[...rest]", all)
}

// me is the token's owner and what the token may do (any valid token, no scope needed).
func me(r *Request) (any, error) {
	type user struct {
		ID          string  `db:"id" json:"id"`
		Username    string  `db:"username" json:"username"`
		DisplayName *string `db:"display_name" json:"displayName"`
	}
	u, err := db.First[user](r.Ctx, "SELECT id, username, display_name FROM users WHERE id = ? LIMIT 1", r.UserID)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, notFound("User")
	}
	prefs, err := preferences.Get(r.Ctx, r.UserID)
	if err != nil {
		return nil, err
	}
	return jsonx.Object{
		{Key: "id", Value: u.ID},
		{Key: "username", Value: u.Username},
		{Key: "displayName", Value: u.DisplayName},
		{Key: "locale", Value: prefs.Locale},
		{Key: "defaultCurrency", Value: prefs.DefaultCurrency},
		{Key: "token", Value: jsonx.Object{
			{Key: "scopes", Value: r.Token.Scopes},
			{Key: "categoryIds", Value: r.Token.CategoryIDs},
			{Key: "accountIds", Value: r.Token.AccountIDs},
			{Key: "hiddenFields", Value: r.Grant.HiddenFields},
		}},
	}, nil
}

// plainJSON is an answer a handler builds itself rather than through the
// endpoint's JSON: it names its charset and has no length.
func plainJSON(status int, v any) *web.Response {
	return web.NewResponse(status, "application/json;charset=utf-8", jsonx.Marshal(v))
}
