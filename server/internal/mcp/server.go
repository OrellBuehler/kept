package mcp

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"log"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/auth"
	"github.com/OrellBuehler/kept/server/internal/clock"
	"github.com/OrellBuehler/kept/server/internal/errs"
	"github.com/OrellBuehler/kept/server/internal/externalapi"
	"github.com/OrellBuehler/kept/server/internal/form"
	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/version"
	"github.com/OrellBuehler/kept/server/internal/web"
)

//go:embed tools.json
var registry []byte

// Tool is a tool's definition as the clients see it, and who may use it.
type Tool struct {
	Scopes []string `json:"scopes"`
	// UnavailableWhen are restrictions ("accounts", "categories") and hidden
	// groups this tool cannot honour: a grant with one of them does not see the
	// tool and cannot call it, even when it holds the scope. A hidden group that
	// only needs fields left out of the answer is not listed here.
	UnavailableWhen []string `json:"unavailableWhen"`
	Wire            struct {
		Name        string          `json:"name"`
		Title       string          `json:"title"`
		Description string          `json:"description"`
		InputSchema json.RawMessage `json:"inputSchema"`
		Annotations json.RawMessage `json:"annotations"`
		Execution   json.RawMessage `json:"execution,omitempty"`
	} `json:"tool"`
	input *schema
}

var catalog struct {
	Instructions string  `json:"instructions"`
	Tools        []*Tool `json:"tools"`
}

func compact(raw json.RawMessage) json.RawMessage {
	if raw == nil {
		return nil
	}
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func init() {
	if err := json.Unmarshal(registry, &catalog); err != nil {
		panic(err)
	}
	for _, t := range catalog.Tools {
		w := &t.Wire
		w.InputSchema, w.Annotations, w.Execution = compact(w.InputSchema), compact(w.Annotations), compact(w.Execution)
		if err := json.Unmarshal(w.InputSchema, &t.input); err != nil {
			panic(err)
		}
	}
}

// Tools are every tool the server knows; a grant sees the ones its scopes and restrictions allow.
func Tools() []*Tool { return catalog.Tools }

// Available reports whether the grant may see and call the tool. The one
// decision point for listing and calling.
func (t *Tool) Available(g *auth.Grant) bool {
	if !g.HasScopes(t.Scopes) {
		return false
	}
	return !slices.ContainsFunc(t.UnavailableWhen, func(r string) bool {
		switch r {
		case "accounts":
			return g.AccountIDs != nil
		case "categories":
			return g.CategoryIDs != nil
		}
		return slices.Contains(g.HiddenFields, r)
	})
}

// session is what one request knows: nothing outlives it.
type session struct {
	e      *web.Event
	grant  *auth.Grant
	origin string
	today  string
}

func newSession(e *web.Event) *session {
	return &session{e, e.Grant, externalapi.PublicOrigin(e.URL), clock.Today()}
}

func (s *session) handle(m message) (any, *rpcError) {
	switch m.method {
	case "initialize":
		return s.initialize(m)
	case "ping":
		return jsonx.Object{}, nil
	case "tools/list":
		return s.list(m)
	case "tools/call":
		return s.call(m)
	}
	return nil, &rpcError{codeMethodNotFound, "Method not found"}
}

func (s *session) initialize(m message) (any, *rpcError) {
	if !m.isInitialize() {
		return nil, invalidParams([]any{"params"}, "object", "Invalid input: expected object, received undefined")
	}
	asked, _ := m.params["protocolVersion"].(string)
	if !slices.Contains(protocols, asked) {
		asked = latestProtocol
	}
	return jsonx.Object{
		{Key: "protocolVersion", Value: asked},
		{Key: "capabilities", Value: jsonx.Object{{Key: "tools", Value: jsonx.Object{{Key: "listChanged", Value: true}}}}},
		{Key: "serverInfo", Value: jsonx.Object{{Key: "name", Value: "kept"}, {Key: "version", Value: version.Version}}},
		{Key: "instructions", Value: catalog.Instructions},
	}, nil
}

func (s *session) list(m message) (any, *rpcError) {
	if cursor, has := m.params["cursor"]; has {
		if _, ok := cursor.(string); !ok {
			return nil, invalidParams([]any{"params", "cursor"}, "string", form.Expected("string", cursor, true))
		}
	}
	tools := []any{}
	for _, t := range catalog.Tools {
		if !t.Available(s.grant) {
			continue
		}
		w := t.Wire
		if hidden := s.grant.HiddenFields; len(hidden) > 0 {
			w.Description += " The owner hides " + strings.Join(hidden, ", ") +
				" from this connection: those fields are left out of the result (not null) and the result's hidden list names them."
		}
		tools = append(tools, w)
	}
	return jsonx.Object{{Key: "tools", Value: tools}}, nil
}

type content struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func failure(message string) any {
	return jsonx.Object{
		{Key: "content", Value: []content{{"text", message}}},
		{Key: "isError", Value: true},
	}
}

func (s *session) call(m message) (any, *rpcError) {
	invalid := func(detail string) (any, *rpcError) {
		return nil, &rpcError{codeInvalidParams, protocolMessage(codeInvalidParams, "Invalid tools/call request: "+detail)}
	}
	given, has := m.params["name"]
	name, ok := given.(string)
	if !ok {
		return invalid(form.Expected("string", given, has) + " at params.name")
	}
	args := map[string]any{}
	if raw, has := m.params["arguments"]; has {
		if args, ok = raw.(map[string]any); !ok {
			return invalid(form.Expected("record", raw, true) + " at params.arguments")
		}
	}
	if _, has := m.params["task"]; has {
		return nil, &rpcError{codeInternal, "Server does not support task creation (required for tools/call)"}
	}
	i := slices.IndexFunc(catalog.Tools, func(t *Tool) bool { return t.Wire.Name == name })
	if i < 0 || !catalog.Tools[i].Available(s.grant) {
		return failure(protocolMessage(codeInvalidParams, "Tool "+name+" not found")), nil
	}
	tool := catalog.Tools[i]
	if problems := tool.input.problems(args); len(problems) > 0 {
		return failure(protocolMessage(codeInvalidParams, "Input validation error: Invalid arguments for tool "+name+": "+strings.Join(problems, "\n"))), nil
	}
	value, err := s.run(tool, args)
	if err != nil {
		if _, message, ok := externalapi.Refusal(err); ok {
			return failure(message), nil
		}
		// The error may carry SQL and bound values: only its types and code are logged.
		log.Printf("mcp tool %s failed: %s", name, errs.Describe(err))
		return failure("An unexpected error occurred."), nil
	}
	text := jsonx.Marshal(value)
	return jsonx.Object{
		{Key: "content", Value: []content{{"text", string(text)}}},
		{Key: "structuredContent", Value: json.RawMessage(text)},
	}, nil
}

func (s *session) run(t *Tool, args map[string]any) (any, error) {
	name := t.Wire.Name
	if err := externalapi.RequireRule(redactions, name, s.grant.HiddenFields); err != nil {
		return nil, err
	}
	run := handlers[name]
	if run == nil {
		return nil, errs.New(errs.Invalid, "This connection may not use "+name+".")
	}
	value, err := run(&toolContext{s, s.e.Ctx, s.grant.UserID}, arguments(args))
	if err != nil {
		return nil, err
	}
	return externalapi.Redact(redactions, name, value, s.grant.HiddenFields)
}
