package web

// Failed is the answer to an unexpected error, for a gate: logged without its message.
func Failed(e *Event, err error) *Response { return (&Server{}).unexpected(e, err) }

// NoOriginCheck leaves out the form-post origin check, as the development mode
// the recorded calls ran in did. Tests only.
var NoOriginCheck bool
