package main

import (
	"net/url"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/workload"
	"gitlab.com/nauri/katana-id/server/internal/workload/workloadtest"
)

func (s *server) exchangeAs(secret, actor, actorType string) (int, map[string]any) {
	form := url.Values{
		"grant_type":         {agenttoken.GrantTypeTokenExchange},
		"subject_token":      {secret},
		"subject_token_type": {agenttoken.TokenTypeGrant},
		"actor_token":        {actor},
		"actor_token_type":   {actorType},
		"audience":           {"calendar"},
		"scope":              {"events:create"},
	}
	return s.do("POST", "/v1/token", form.Encode(), "Content-Type", "application/x-www-form-urlencoded")
}

// A grant for one workload: its secret is worth nothing to anyone else.
func TestGrantForAWorkload(t *testing.T) {
	acme := workloadtest.New(t, "acme.com")
	s := newServer(t)
	var err error
	if s.agents.Workloads, err = workload.New(t.Context(), issuerURL, acme.Spec(), acme.Trust()); err != nil {
		t.Fatal(err)
	}
	cookie := s.signIn()
	const scheduler = "spiffe://acme.com/scheduler"

	code, g := s.do("POST", "/v1/grants", `{"agent_id":"scheduler-7","scopes":["events:create"],"audiences":["calendar"],"workload":"`+scheduler+`"}`, "Cookie", cookie)
	if code != 201 || g["workload"] != scheduler {
		t.Fatalf("grant: %d %v", code, g)
	}
	matchesSpec(t, "CreatedGrant", g)
	secret := g["secret"].(string)
	if _, l := s.do("GET", "/v1/grants", "", "Cookie", cookie); l["grants"].([]any)[0].(map[string]any)["workload"] != scheduler {
		t.Fatalf("the list doesn't say whose it is: %v", l)
	}

	svid := acme.SVID(scheduler, time.Minute, issuerURL)
	var tok map[string]any
	for range 500 { // the bundle comes in the background
		if code, tok = s.exchangeAs(secret, svid, agenttoken.TokenTypeJWT); code != 503 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if code != 200 {
		t.Fatalf("the workload itself: %d %v", code, tok)
	}
	if code, v := s.do("POST", "/v1/verify", "", "Authorization", "Bearer "+tok["access_token"].(string), "Katana-Audience", "calendar"); code != 200 || v["act"].(map[string]any)["sub"] != "scheduler-7" {
		t.Fatalf("its token: %d %v", code, v)
	}

	for name, try := range map[string][2]string{
		"the secret and the agent's name":  {"scheduler-7", agenttoken.TokenTypeAgentID},
		"the workload's name, not its JWT": {scheduler, agenttoken.TokenTypeAgentID},
		"another workload":                 {acme.SVID("spiffe://acme.com/mailer", time.Minute, issuerURL), agenttoken.TokenTypeJWT},
		"an SVID meant for a tool":         {acme.SVID(scheduler, time.Minute, "calendar"), agenttoken.TokenTypeJWT},
		"an old SVID":                      {acme.SVID(scheduler, -2*time.Minute, issuerURL), agenttoken.TokenTypeJWT},
		"a token of Katana's own":          {tok["access_token"].(string), agenttoken.TokenTypeJWT},
	} {
		if code, r := s.exchangeAs(secret, try[0], try[1]); code != 400 || r["error"] != "invalid_grant" {
			t.Errorf("%s: %d %v", name, code, r)
		}
	}

	// An SVID can't stand in for the agent's name on a grant without a workload.
	_, plain := s.grant(cookie, "scheduler-7")
	if code, r := s.exchangeAs(plain, svid, agenttoken.TokenTypeJWT); code != 400 || r["error"] != "invalid_grant" {
		t.Errorf("an SVID for a plain grant: %d %v", code, r)
	}
	if code, r := s.do("POST", "/v1/grants", `{"agent_id":"a","scopes":["x"],"audiences":["calendar"],"workload":"spiffe://evil.com/scheduler"}`, "Cookie", cookie); code != 400 {
		t.Errorf("a grant for a domain nobody trusts: %d %v", code, r)
	}

	// If the server stops trusting the domain, the grant stops too: it must not
	// turn into one that anybody can use.
	s.agents.Workloads = nil
	if code, r := s.exchangeAs(secret, svid, agenttoken.TokenTypeJWT); code != 503 || r["error"] != "temporarily_unavailable" {
		t.Errorf("without trust domains: %d %v", code, r)
	}
	if code, r := s.exchangeAs(secret, "scheduler-7", agenttoken.TokenTypeAgentID); code != 400 {
		t.Errorf("without trust domains, by name: %d %v", code, r)
	}
}

func matchesSpec(t *testing.T, schema string, got map[string]any) {
	t.Helper()
	_, doc := readSpec(t, specPath)
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	if err := c.AddResource("spec.json", doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile("spec.json#/components/schemas/" + schema)
	if err != nil {
		t.Fatal(err)
	}
	if err := sch.Validate(got); err != nil {
		t.Error(err)
	}
}
