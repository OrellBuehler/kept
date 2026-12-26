// Package reports answers the reports page and its downloads.
package reports

import (
	"slices"
	"strconv"

	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/export"
	"github.com/OrellBuehler/kept/server/internal/ledger"
	"github.com/OrellBuehler/kept/server/internal/money"
	"github.com/OrellBuehler/kept/server/internal/reports"
	"github.com/OrellBuehler/kept/server/internal/web"
)

type account struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Currency string  `json:"currency"`
	IBAN     *string `json:"iban"`
	Archived bool    `json:"archived"`
}

func load(e *web.Event) (any, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	today := clock.Today()
	list, err := ledger.ListAccounts(e.Ctx, user.ID, today)
	if err != nil {
		return nil, err
	}
	accounts := make([]account, len(list))
	for i, a := range list {
		accounts[i] = account{a.ID, a.Name, a.Currency, a.IBAN, a.Archived}
	}
	return web.M{
		"today": today,
		"hasShared": slices.ContainsFunc(list, func(a ledger.AccountView) bool {
			return !a.Archived && a.ShareBps < money.FullShare
		}),
		"accounts": accounts,
	}, nil
}

func attachment(contentType, fileName string) *web.Response {
	return web.NewResponse(200, contentType, nil).
		Set("Content-Disposition", `attachment; filename="`+fileName+`"`).
		Set("X-Content-Type-Options", "nosniff").
		Set("Cache-Control", "private, no-store")
}

func download(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	kind := e.Params["kind"]
	if !reports.IsKind(kind) {
		return nil, web.NewError(404, "Unknown report.")
	}
	query := e.URL.Query()
	param := func(name string) *string {
		if !query.Has(name) {
			return nil
		}
		return new(query.Get(name))
	}
	built, err := reports.BuildReport(e.Ctx, user.ID, kind, reports.Params{
		Account: param("account"), From: param("from"), To: param("to"), Year: param("year"), Basis: param("basis")}, "")
	if failure := errs.As(err); failure != nil {
		status := 400
		if failure.Code == errs.NotFoundCode {
			status = 404
		}
		return nil, web.NewError(status, failure.Message)
	}
	if err != nil {
		return nil, err
	}
	response := attachment("application/pdf", built.FileName).Set("Content-Length", strconv.Itoa(len(built.Bytes)))
	response.Body = built.Bytes
	return response, nil
}

func yearEnd(e *web.Event) (*web.Response, error) {
	user, err := e.RequireUser()
	if err != nil {
		return nil, err
	}
	year, err := reports.ParseYear(new(e.Query("year")))
	if err != nil {
		return nil, web.NewError(400, err.Error())
	}
	folder, err := export.YearEndFolder(e.Ctx, user.ID, year, export.YearEndOptions{})
	if err != nil {
		return nil, err
	}
	response := attachment("application/zip", folder.FileName)
	response.Stream = folder.Write
	return response, nil
}

func init() {
	web.RegisterPage(web.Page{Route: "(app)/reports", App: "reports", Load: load})
	web.RegisterEndpoint(web.Endpoint{Route: "(app)/reports/[kind]", App: "reports/[kind]",
		Methods: map[string]web.Handler{"GET": download}})
	web.RegisterEndpoint(web.Endpoint{Route: "(app)/reports/year-end", App: "reports/year-end",
		Methods: map[string]web.Handler{"GET": yearEnd}})
}
