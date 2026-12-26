package mcp

import (
	"encoding/json"
	"math"
	"mime"
	"slices"
	"strconv"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/web"
)

// MaxBodyBytes is the largest JSON-RPC body accepted; a tool call is a few hundred bytes.
const (
	MaxBodyBytes = 256 * 1024
	maxBatch     = 100
)

const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
	codeTransport      = -32000
)

const latestProtocol = "2025-11-25"

var protocols = []string{latestProtocol, "2025-06-18", "2025-03-26", "2024-11-05", "2024-10-07"}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// protocolMessage is the message of a refusal of the MCP error type, which names its code.
func protocolMessage(code int, message string) string {
	return "MCP error " + strconv.Itoa(code) + ": " + message
}

func rpcResponse(status int, contentType string, v any) *web.Response {
	return web.NewResponse(status, contentType, jsonx.Marshal(v))
}

// refuse is a refusal of the handler itself.
func refuse(status int, message string) *web.Response {
	return rpcResponse(status, "application/json;charset=utf-8", jsonx.Object{
		{Key: "jsonrpc", Value: "2.0"}, {Key: "id", Value: nil}, {Key: "error", Value: rpcError{codeTransport, message}},
	})
}

// transportError is a refusal of the transport, before any message is handled.
func transportError(status, code int, message string) *web.Response {
	return rpcResponse(status, "application/json", jsonx.Object{
		{Key: "jsonrpc", Value: "2.0"}, {Key: "error", Value: rpcError{code, message}}, {Key: "id", Value: nil},
	})
}

// message is one JSON-RPC message; a request has an id and a method.
type message struct {
	id     any
	method string
	params map[string]any
}

func isID(v any) bool {
	switch n := v.(type) {
	case string:
		return true
	case float64:
		return n == math.Trunc(n) && math.Abs(n) <= 1<<53-1
	}
	return false
}

func onlyKeys(o map[string]any, keys ...string) bool {
	for k := range o {
		if !slices.Contains(keys, k) {
			return false
		}
	}
	return true
}

// parseMessage checks the shape of a request, a notification or a response.
func parseMessage(v any) (message, bool) {
	var m message
	o, ok := v.(map[string]any)
	if !ok || o["jsonrpc"] != "2.0" {
		return m, false
	}
	id, hasID := o["id"]
	if hasID && !isID(id) {
		return m, false
	}
	if method, ok := o["method"].(string); ok {
		if !onlyKeys(o, "jsonrpc", "id", "method", "params") {
			return m, false
		}
		m.id, m.method = id, method
		raw, has := o["params"]
		if !has {
			return m, true
		}
		if m.params, ok = raw.(map[string]any); !ok {
			return m, false
		}
		if meta, has := m.params["_meta"]; has {
			fields, ok := meta.(map[string]any)
			if !ok {
				return m, false
			}
			if token, has := fields["progressToken"]; has && !isID(token) {
				return m, false
			}
		}
		return m, true
	}
	if result, has := o["result"]; has {
		_, ok := result.(map[string]any)
		return m, ok && hasID && onlyKeys(o, "jsonrpc", "id", "result")
	}
	failure, ok := o["error"].(map[string]any)
	if !ok || !onlyKeys(o, "jsonrpc", "id", "error") {
		return m, false
	}
	code, isNumber := failure["code"].(float64)
	_, isText := failure["message"].(string)
	return m, isNumber && code == math.Trunc(code) && isText
}

func (m message) isRequest() bool { return m.method != "" && m.id != nil }

func (m message) isInitialize() bool {
	if m.method != "initialize" {
		return false
	}
	info, ok := m.params["clientInfo"].(map[string]any)
	if !ok {
		return false
	}
	_, name := info["name"].(string)
	_, version := info["version"].(string)
	_, asked := m.params["protocolVersion"].(string)
	_, capabilities := m.params["capabilities"].(map[string]any)
	return name && version && asked && capabilities
}

// serve answers one request. There is no session: the client's initialize and
// each later call are independent, and there is no stream of the server's own,
// so GET and DELETE are 405 as the transport specification allows.
func serve(e *web.Event) (*web.Response, error) {
	if e.Grant == nil {
		refused := web.Unauthorized("A bearer token is required.", Challenge(externalapi.PublicOrigin(e.URL), false))
		return refused.Set("Content-Type", "application/json;charset=utf-8"), nil
	}
	if e.Method != "POST" {
		return refuse(405, "Method not allowed.").Set("Allow", "POST"), nil
	}
	if declared, err := strconv.ParseFloat(e.Header.Get("Content-Length"), 64); err == nil && !math.IsInf(declared, 0) && declared > MaxBodyBytes {
		return refuse(413, "Request body too large."), nil
	}
	accept := strings.Join(e.Header.Values("Accept"), ", ")
	if !strings.Contains(accept, "application/json") || !strings.Contains(accept, "text/event-stream") {
		return transportError(406, codeTransport, "Not Acceptable: Client must accept both application/json and text/event-stream"), nil
	}
	if kind, _, _ := mime.ParseMediaType(e.Header.Get("Content-Type")); kind != "application/json" {
		return transportError(415, codeTransport, "Unsupported Media Type: Content-Type must be application/json"), nil
	}
	if len(e.Body) > MaxBodyBytes {
		return transportError(413, codeTransport, "Payload Too Large: Request body must not exceed "+strconv.Itoa(MaxBodyBytes)+" bytes"), nil
	}
	var raw any
	if err := json.Unmarshal([]byte(strings.TrimPrefix(strings.ToValidUTF8(string(e.Body), "\uFFFD"), "\uFEFF")), &raw); err != nil {
		return transportError(400, codeParse, "Parse error: Invalid JSON"), nil
	}
	list, batch := raw.([]any)
	if !batch {
		list = []any{raw}
	}
	if len(list) > maxBatch {
		return transportError(400, codeInvalidRequest, "Invalid Request: Batch must not exceed "+strconv.Itoa(maxBatch)+" messages"), nil
	}
	messages := make([]message, len(list))
	for i, v := range list {
		m, ok := parseMessage(v)
		if !ok {
			return transportError(400, codeParse, "Parse error: Invalid JSON-RPC message"), nil
		}
		messages[i] = m
	}
	if slices.ContainsFunc(messages, message.isInitialize) {
		if len(messages) > 1 {
			return transportError(400, codeInvalidRequest, "Invalid Request: Only one initialization request is allowed"), nil
		}
	} else if v := e.Header.Values("Mcp-Protocol-Version"); len(v) > 0 {
		if version := strings.Join(v, ", "); !slices.Contains(protocols, version) {
			return transportError(400, codeTransport, "Bad Request: Unsupported protocol version: "+version+" (supported versions: "+strings.Join(protocols, ", ")+")"), nil
		}
	}
	// One answer per id, in the order the ids first appear.
	var ids []any
	answers := map[any]jsonx.Object{}
	s := newSession(e)
	for _, m := range messages {
		if !m.isRequest() {
			continue
		}
		if _, seen := answers[m.id]; !seen {
			ids = append(ids, m.id)
		}
		result, failure := s.handle(m)
		if failure != nil {
			answers[m.id] = jsonx.Object{{Key: "jsonrpc", Value: "2.0"}, {Key: "id", Value: m.id}, {Key: "error", Value: *failure}}
		} else {
			answers[m.id] = jsonx.Object{{Key: "result", Value: result}, {Key: "jsonrpc", Value: "2.0"}, {Key: "id", Value: m.id}}
		}
	}
	switch len(ids) {
	case 0:
		return web.NewResponse(202, "", nil), nil
	case 1:
		return rpcResponse(200, "application/json", answers[ids[0]]), nil
	}
	all := make([]jsonx.Object, len(ids))
	for i, id := range ids {
		all[i] = answers[id]
	}
	return rpcResponse(200, "application/json", all), nil
}

// invalidParams is how a request of a known method with the wrong parameters is
// answered: the problems as a JSON list.
func invalidParams(path []any, expected, text string) *rpcError {
	issue := jsonx.Object{{Key: "expected", Value: expected}, {Key: "code", Value: "invalid_type"}, {Key: "path", Value: path}, {Key: "message", Value: text}}
	out, err := json.MarshalIndent(json.RawMessage(jsonx.Marshal([]any{issue})), "", "  ")
	if err != nil {
		return &rpcError{codeInternal, "Internal error"}
	}
	return &rpcError{codeInternal, string(out)}
}
