package externalapi

import (
	"net/url"

	"github.com/OrellBuehler/kept/server/internal/oauth"
)

// PublicOrigin is the public URL of this instance: ORIGIN when set and valid
// (behind a proxy the request URL may be an internal one), else the request's own.
func PublicOrigin(requestURL *url.URL) string { return oauth.IssuerOf(requestURL) }

func BillURL(origin, id string) string { return origin + "/bills/" + url.PathEscape(id) }

// TransactionURL: transactions have no page of their own, the account page opens one in its detail sheet.
func TransactionURL(origin, accountID, id string) string {
	return origin + "/accounts/" + url.PathEscape(accountID) + "?tx=" + url.QueryEscape(id)
}
