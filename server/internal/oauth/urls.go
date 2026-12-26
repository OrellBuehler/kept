package oauth

import (
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/OrellBuehler/kept/server/internal/jsonx"
	"github.com/OrellBuehler/kept/server/internal/scopes"
)

const (
	AuthorizePath                   = "/oauth/authorize"
	TokenPath                       = "/oauth/token"
	RegisterPath                    = "/oauth/register"
	RevokePath                      = "/oauth/revoke"
	MCPResourcePath                 = "/api/mcp"
	ProtectedResourceMetadataPath   = "/.well-known/oauth-protected-resource"
	AuthorizationServerMetadataPath = "/.well-known/oauth-authorization-server"
)

// SupportedScopes are what a client is told about: the read permissions, the
// minimal set for basic use (MCP asks for exactly that). A client that wants
// more names write scopes explicitly, and the owner decides on the consent page
// either way.
var SupportedScopes = scopes.Groups[0].Scopes

// IssuerOf is the public address of this instance: ORIGIN when set and valid
// (behind a proxy the request URL may be an internal one), else the origin the
// request came in on. It is the authorization server's identifier in metadata
// and in the `iss` parameter, so it must be the address clients use.
func IssuerOf(requestURL *url.URL) string {
	if configured := strings.TrimSpace(os.Getenv("ORIGIN")); configured != "" {
		if u, ok := parseURL(configured); ok && (u.scheme == "http" || u.scheme == "https") {
			return u.Origin()
		}
	}
	u, ok := parseURL(requestURL.Scheme + "://" + requestURL.Host)
	if !ok {
		return requestURL.Scheme + "://" + requestURL.Host
	}
	return u.Origin()
}

// MCPResourceOf is the canonical URI of the MCP server: what tokens are issued for (RFC 8707).
func MCPResourceOf(requestURL *url.URL) string { return IssuerOf(requestURL) + MCPResourcePath }

// ResourceMetadataURLOf is where the metadata of /api/mcp is (RFC 9728, path-suffixed form).
func ResourceMetadataURLOf(origin string) string {
	return origin + ProtectedResourceMetadataPath + MCPResourcePath
}

// IsMCPResource: whether value names the MCP resource of the request, ignoring
// the case of scheme and host and a trailing slash.
func IsMCPResource(value string, requestURL *url.URL) bool {
	u, ok := parseURL(value)
	if !ok || u.query != "" || u.fragment != "" || strings.Contains(value, "#") || !u.hierarchical {
		return false
	}
	return u.Origin()+strings.TrimRight(u.path, "/") == MCPResourceOf(requestURL)
}

func ProtectedResourceMetadata(requestURL *url.URL) jsonx.Object {
	return jsonx.Object{
		{Key: "resource", Value: MCPResourceOf(requestURL)},
		{Key: "authorization_servers", Value: []string{IssuerOf(requestURL)}},
		{Key: "scopes_supported", Value: slices.Clone(SupportedScopes)},
		{Key: "bearer_methods_supported", Value: []string{"header"}},
		{Key: "resource_name", Value: "Kept"},
	}
}

func AuthorizationServerMetadata(requestURL *url.URL) jsonx.Object {
	issuer := IssuerOf(requestURL)
	return jsonx.Object{
		{Key: "issuer", Value: issuer},
		{Key: "authorization_endpoint", Value: issuer + AuthorizePath},
		{Key: "token_endpoint", Value: issuer + TokenPath},
		{Key: "registration_endpoint", Value: issuer + RegisterPath},
		{Key: "revocation_endpoint", Value: issuer + RevokePath},
		{Key: "response_types_supported", Value: []string{"code"}},
		{Key: "response_modes_supported", Value: []string{"query"}},
		{Key: "grant_types_supported", Value: []string{"authorization_code", "refresh_token"}},
		{Key: "token_endpoint_auth_methods_supported", Value: []string{"none"}},
		{Key: "revocation_endpoint_auth_methods_supported", Value: []string{"none"}},
		{Key: "code_challenge_methods_supported", Value: []string{"S256"}},
		{Key: "scopes_supported", Value: slices.Clone(SupportedScopes)},
		{Key: "authorization_response_iss_parameter_supported", Value: true},
	}
}
