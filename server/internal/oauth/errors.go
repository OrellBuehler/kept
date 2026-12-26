package oauth

import (
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// Error is an error answer of an OAuth endpoint (RFC 6749 section 5.2, RFC
// 7591 section 3.2.2, RFC 7009). Descriptions are fixed texts, never an echo of
// the request or of a database error.
type Error struct {
	Code        string
	Description string
	Status      int
	Headers     map[string]string
}

func (e *Error) Error() string { return e.Description }

func oauthError(code, description string) *Error {
	return &Error{Code: code, Description: description, Status: 400}
}

// Response is the error as answered, without the CORS headers.
func (e *Error) Response() *web.Response {
	r := web.NewResponse(e.Status, jsonType, jsonx.Marshal(jsonx.Object{{Key: "error", Value: e.Code}, {Key: "error_description", Value: e.Description}})).
		Set("Cache-Control", "no-store").Set("Pragma", "no-cache")
	for k, v := range e.Headers {
		r.Set(k, v)
	}
	return r
}
