package agenttoken

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Metadata is what an authorization server publishes about itself (RFC
// 8414), so that a client that knows only the issuer finds the token
// endpoint and the keys. An MCP client, for one, reads the issuer from a
// tool's protected resource metadata (RFC 9728) and then fetches this.
type Metadata struct {
	Issuer             string `json:"issuer"`
	TokenEndpoint      string `json:"token_endpoint"`
	JWKSURI            string `json:"jwks_uri"`
	RevocationEndpoint string `json:"revocation_endpoint,omitempty"`

	GrantTypesSupported []string `json:"grant_types_supported"`
	// ResponseTypesSupported is required by RFC 8414; it's empty when there
	// is no authorization endpoint.
	ResponseTypesSupported                 []string `json:"response_types_supported"`
	TokenEndpointAuthMethodsSupported      []string `json:"token_endpoint_auth_methods_supported"`
	RevocationEndpointAuthMethodsSupported []string `json:"revocation_endpoint_auth_methods_supported,omitempty"`
	ServiceDocumentation                   string   `json:"service_documentation,omitempty"`
}

// MetadataFor describes a Katana API whose public URL is the issuer: token
// exchange at /v1/token, keys at /.well-known/jwks.json and RFC 7009
// revocation at /v1/revoke, none of which takes client authentication (the
// grant secret is the agent's credential, and anyone holding a token may
// revoke it).
func MetadataFor(issuer string) Metadata {
	base := strings.TrimSuffix(issuer, "/")
	return Metadata{
		Issuer:                                 issuer,
		TokenEndpoint:                          base + "/v1/token",
		JWKSURI:                                base + "/.well-known/jwks.json",
		RevocationEndpoint:                     base + "/v1/revoke",
		GrantTypesSupported:                    []string{GrantTypeTokenExchange},
		ResponseTypesSupported:                 []string{},
		TokenEndpointAuthMethodsSupported:      []string{"none"},
		RevocationEndpointAuthMethodsSupported: []string{"none"},
	}
}

// MetadataPath is where RFC 8414 puts an issuer's metadata: the well-known
// name goes between the host and the issuer's path, so the metadata of
// https://example.com/katana is at /.well-known/oauth-authorization-server/katana.
func MetadataPath(issuer string) (string, error) {
	u, err := url.Parse(issuer)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("agenttoken: the issuer must be an http(s) URL with no query or fragment, not %q", issuer)
	}
	return "/.well-known/oauth-authorization-server" + strings.TrimSuffix(u.EscapedPath(), "/"), nil
}

// MetadataHandler serves m as JSON. It changes only when the server is
// redeployed, so clients may cache it for an hour.
func MetadataHandler(m Metadata) http.Handler {
	body, err := json.Marshal(m)
	if err != nil {
		panic(err) // strings and lists of strings
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Write(body)
	})
}
