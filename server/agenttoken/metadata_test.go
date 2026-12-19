package agenttoken

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestMetadataPath(t *testing.T) {
	for issuer, want := range map[string]string{
		"https://api.katanaid.com":        "/.well-known/oauth-authorization-server",
		"https://api.katanaid.com/":       "/.well-known/oauth-authorization-server",
		"https://example.com/katana":      "/.well-known/oauth-authorization-server/katana",
		"https://example.com/a/b/":        "/.well-known/oauth-authorization-server/a/b",
		"http://127.0.0.1:8080":           "/.well-known/oauth-authorization-server",
		"https://example.com/katana?x=1":  "",
		"https://example.com/katana#frag": "",
		"api.katanaid.com":                "",
		"ftp://example.com":               "",
		"https://":                        "",
	} {
		got, err := MetadataPath(issuer)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("%q: %q, %v; want %q", issuer, got, err, want)
		}
	}
}

// TestMetadata checks the document a client reads: the fields RFC 8414
// requires, and endpoints under the issuer.
func TestMetadata(t *testing.T) {
	w := httptest.NewRecorder()
	MetadataHandler(MetadataFor("https://api.katanaid.com/")).ServeHTTP(w, httptest.NewRequest("GET", "/.well-known/oauth-authorization-server", nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Content-Type"))
	}
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"issuer":                                     "https://api.katanaid.com/",
		"token_endpoint":                             "https://api.katanaid.com/v1/token",
		"jwks_uri":                                   "https://api.katanaid.com/.well-known/jwks.json",
		"revocation_endpoint":                        "https://api.katanaid.com/v1/revoke",
		"grant_types_supported":                      []any{GrantTypeTokenExchange},
		"response_types_supported":                   []any{},
		"token_endpoint_auth_methods_supported":      []any{"none"},
		"revocation_endpoint_auth_methods_supported": []any{"none"},
	}
	got, _ := json.Marshal(m)
	exp, _ := json.Marshal(want)
	if string(got) != string(exp) {
		t.Errorf("got  %s\nwant %s", got, exp)
	}
}
