package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

const specPath = "../../api/openapi.yaml"

type spec struct {
	Paths map[string]map[string]struct {
		OperationID string `yaml:"operationId"`
	}
}

func readSpec(t *testing.T, path string) (s spec, doc any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	var v any
	if err := yaml.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	j, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if doc, err = jsonschema.UnmarshalJSON(bytes.NewReader(j)); err != nil {
		t.Fatal(err)
	}
	return s, doc
}

// Every route is in a spec, and every operation in a spec is a route.
func TestSpecMatchesRouter(t *testing.T) {
	s := newServer(t)
	documented := map[string]bool{}
	for _, path := range []string{specPath, "../../api/normalize/openapi.yaml"} {
		sp, _ := readSpec(t, path)
		for p, ops := range sp.Paths {
			for method := range ops {
				documented[strings.ToUpper(method)+" "+p] = true
			}
		}
	}
	routed := map[string]bool{}
	err := chi.Walk(s.h.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if route != "/" {
			route = strings.TrimSuffix(route, "/")
		}
		if route == "/v1/verify" && method != http.MethodPost {
			return nil // takes any method; the spec documents POST
		}
		routed[method+" "+route] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for r := range routed {
		if !documented[r] {
			t.Errorf("%s is served but in no spec", r)
		}
	}
	for d := range documented {
		if !routed[d] {
			t.Errorf("%s is in a spec but not served", d)
		}
	}
}

// Real answers have the shapes the spec promises.
func TestResponsesMatchSpec(t *testing.T) {
	s := newServer(t)
	_, doc := readSpec(t, specPath)
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	if err := c.AddResource("spec.json", doc); err != nil {
		t.Fatal(err)
	}
	matches := func(schema string, w *httptest.ResponseRecorder, status int) map[string]any {
		t.Helper()
		if w.Code != status {
			t.Fatalf("%s: got %d %s, want %d", schema, w.Code, w.Body, status)
		}
		sch, err := c.Compile("spec.json#/components/schemas/" + schema)
		if err != nil {
			t.Fatal(err)
		}
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(w.Body.Bytes()))
		if err != nil {
			t.Fatalf("%s: %v in %s", schema, err, w.Body)
		}
		if err := sch.Validate(v); err != nil {
			t.Errorf("%s: %v\n%s", schema, err, w.Body)
		}
		m, _ := v.(map[string]any)
		return m
	}
	call := func(method, path, body string, headers ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		s.h.ServeHTTP(w, r)
		return w
	}
	cookie := s.signIn()
	const newGrant = `{"agent_id":"scheduler-7","scopes":["events:create"],"audiences":["calendar"],"days":7}`

	matches("Problem", call("GET", "/v1/grants", ""), 401)
	matches("Problem", call("POST", "/v1/grants", `{}`, "Cookie", cookie), 400)
	matches("Problem", call("DELETE", "/v1/grants/nope", "", "Cookie", cookie), 404)
	g := matches("CreatedGrant", call("POST", "/v1/grants", newGrant, "Cookie", cookie), 201)
	secret := g["secret"].(string)

	tok := s.token(secret, "scheduler-7")
	good := []string{"Authorization", "Bearer " + tok, "Katana-Audience", "calendar"}
	matches("ActiveToken", call("POST", "/v1/verify", "", good...), 200)
	matches("InactiveToken", call("POST", "/v1/verify", ""), 401)
	matches("InactiveToken", call("POST", "/v1/verify", "", "Authorization", "Bearer "+tok), 400)
	matches("InactiveToken", call("POST", "/v1/verify", "", "Authorization", "Bearer "+tok, "Katana-Audience", "mail"), 401)
	matches("Jwks", call("GET", "/.well-known/jwks.json", ""), 200)
	const form = "application/x-www-form-urlencoded"
	matches("OAuthError", call("POST", "/v1/token", "grant_type=password", "Content-Type", form), 400)
	matches("OAuthError", call("POST", "/v1/revoke", "", "Content-Type", form), 400)

	if code, body := s.exchange(secret, "scheduler-7", "calendar", "events:create"); code == 200 {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		w.Body.Write(b)
		matches("TokenResponse", w, 200)
	} else {
		t.Fatalf("exchange: %d %v", code, body)
	}

	if w := call("POST", "/v1/revoke", "token="+tok, "Content-Type", form); w.Code != 200 {
		t.Fatalf("revoke: %d", w.Code)
	}
	for _, event := range s.firstEvents() {
		w := httptest.NewRecorder()
		w.Body.WriteString(event)
		matches("Revocation", w, 200)
	}
	if e := matches("InactiveToken", call("POST", "/v1/verify", "", good...), 401); e["error"] != "revoked" {
		t.Fatalf("after revoke: %v", e)
	}
}
