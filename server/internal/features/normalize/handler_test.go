package normalize_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"gitlab.com/nauri/katana-id/server/internal/features/normalize"
	"gitlab.com/nauri/katana-id/server/internal/features/normalize/datetime"
)

func server(proxies int) http.Handler {
	r := chi.NewRouter()
	r.Route("/v1", normalize.NewHandler(normalize.Config{
		Normalizers: []normalize.Normalizer{datetime.New()},
		SessionEmail: func(r *http.Request) (string, bool) {
			c, err := r.Cookie("session")
			return "a@example.com", err == nil && c.Value == "good"
		},
		TrustedProxies: proxies,
	}).Routes)
	return r
}

type call struct {
	method, path, body string
	ip, forwarded      string
	header             http.Header
	session            bool
}

func do(t *testing.T, h http.Handler, c call) (int, map[string]any, *httptest.ResponseRecorder) {
	t.Helper()
	if c.method == "" {
		c.method = http.MethodPost
	}
	if c.path == "" {
		c.path = "/v1/normalize/datetime"
	}
	r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
	if c.ip != "" {
		r.RemoteAddr = c.ip
	}
	if c.forwarded != "" {
		r.Header.Set("X-Forwarded-For", c.forwarded)
	}
	for k, v := range c.header {
		r.Header[k] = v
	}
	if c.session {
		r.AddCookie(&http.Cookie{Name: "session", Value: "good"})
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s: %v in %q", c.path, err, w.Body)
	}
	return w.Code, body, w
}

const hcm = `"context":{"reference_time":"2026-12-16T10:00:00Z","timezone":"Asia/Ho_Chi_Minh"}`

func TestNormalizeEnvelope(t *testing.T) {
	code, body, _ := do(t, server(0), call{body: `{"input":"thứ 2 tuần sau lúc 3h chiều",` + hcm + `}`})
	if code != 200 || body["status"] != "ok" || body["normalizer"] != "datetime" || body["version"] != "1" {
		t.Fatalf("%d %v", code, body)
	}
	result := body["result"].(map[string]any)
	if result["start"] != "2026-12-21T15:00:00+07:00" || result["timezone"] != "Asia/Ho_Chi_Minh" || result["language"] != "vi" {
		t.Errorf("result %v", result)
	}
	span := body["spans"].([]any)[0].(map[string]any)
	if span["start"] != 0.0 || span["end"] != 27.0 {
		t.Errorf("span %v", span)
	}
	meta := body["meta"].(map[string]any)
	if meta["engine"] != "rules" || meta["cached"] != false || !strings.HasPrefix(meta["request_id"].(string), "req_") {
		t.Errorf("meta %v", meta)
	}

	code, body, _ = do(t, server(0), call{body: `{"input":"hello"}`})
	if code != 200 || body["status"] != "unparsed" || body["result"] != nil || body["alternatives"] == nil || body["spans"] == nil || body["warnings"] == nil {
		t.Errorf("unparsed: %d %v", code, body)
	}
}

func TestProblems(t *testing.T) {
	tests := []struct {
		name string
		call call
		code int
		want string
	}{
		{"unknown id", call{path: "/v1/normalize/phone", body: `{"input":"x"}`}, 404, "unknown_normalizer"},
		{"not json", call{body: `hello`}, 400, "invalid_request"},
		{"trailing data", call{body: `{"input":"mai"}{}`}, 400, "invalid_request"},
		{"no input", call{body: `{}`}, 400, "invalid_request"},
		{"blank input", call{body: `{"input":"  "}`}, 400, "invalid_request"},
		{"long input", call{body: `{"input":"` + strings.Repeat("ạ", 2001) + `"}`}, 413, "input_too_long"},
		{"huge body", call{body: `{"input":"` + strings.Repeat("a", 70000) + `"}`}, 413, "input_too_long"},
		{"bad zone", call{body: `{"input":"mai","context":{"timezone":"Mars/Base"}}`}, 400, "invalid_request"},
		{"server zone", call{body: `{"input":"mai","context":{"timezone":"Local"}}`}, 400, "invalid_request"},
		{"bad reference", call{body: `{"input":"mai","context":{"reference_time":"today"}}`}, 400, "invalid_request"},
		{"bad locale", call{body: `{"input":"mai","context":{"locales":["fr"]}}`}, 400, "invalid_request"},
		{"bad country", call{body: `{"input":"mai","context":{"country":"vn"}}`}, 400, "invalid_request"},
		{"bad option", call{body: `{"input":"mai","options":{"prefer":"soon"}}`}, 400, "invalid_request"},
		{"api key", call{body: `{"input":"mai"}`, header: http.Header{"Authorization": {"Bearer ktn_x"}}}, 401, "unauthorized"},
		{"empty batch", call{path: "/v1/normalize/datetime/batch", body: `{"items":[]}`}, 400, "invalid_request"},
		{"bad batch item", call{path: "/v1/normalize/datetime/batch", body: `{"items":[{"input":"mai"},{}]}`}, 400, "invalid_request"},
	}
	for _, tt := range tests {
		code, body, w := do(t, server(0), tt.call)
		if code != tt.code || body["code"] != tt.want || body["status"] != float64(tt.code) || w.Header().Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: %d %v", tt.name, code, body)
		}
	}
}

func TestAnonymousLimit(t *testing.T) {
	h := server(0)
	mai := `{"input":"mai"}`
	// Rejected requests don't count.
	for range 5 {
		do(t, h, call{body: `{}`, ip: "203.0.113.1:1000"})
	}
	for i := range 3 {
		// A new port or a made-up X-Forwarded-For is still the same caller.
		c := call{body: mai, ip: fmt.Sprintf("203.0.113.1:%d", i+1), forwarded: fmt.Sprintf("10.0.0.%d", i)}
		if code, body, _ := do(t, h, c); code != 200 {
			t.Fatalf("try %d: %d %v", i+1, code, body)
		}
	}
	code, body, w := do(t, h, call{body: mai, ip: "203.0.113.1:9"})
	if code != 429 || body["code"] != "rate_limited" || w.Header().Get("Retry-After") == "" {
		t.Errorf("4th try: %d %v", code, body)
	}
	if code, _, _ := do(t, h, call{body: mai, ip: "203.0.113.2:1"}); code != 200 {
		t.Errorf("another address: %d", code)
	}
	if code, _, _ := do(t, h, call{body: mai, ip: "203.0.113.1:9", session: true}); code != 200 {
		t.Errorf("signed in: %d", code)
	}
}

func TestLimitBehindProxy(t *testing.T) {
	h := server(1)
	// The proxy appends the real address; the client controls everything before it.
	for i := range 4 {
		c := call{body: `{"input":"mai"}`, ip: "10.0.0.1:1", forwarded: fmt.Sprintf("1.2.3.%d, 198.51.100.7", i)}
		if code, _, _ := do(t, h, c); (code == 200) != (i < 3) {
			t.Errorf("try %d: %d", i+1, code)
		}
	}
	if code, _, _ := do(t, h, call{body: `{"input":"mai"}`, ip: "10.0.0.1:1", forwarded: "198.51.100.8"}); code != 200 {
		t.Errorf("another client: %d", code)
	}
}

func TestBatch(t *testing.T) {
	batch := call{path: "/v1/normalize/datetime/batch", session: true, body: `{"items":[{"id":"a","input":"ngày mai"},{"input":"hello"}],` + hcm + `}`}
	code, body, _ := do(t, server(0), batch)
	if code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	results := body["results"].([]any)
	first, second := results[0].(map[string]any), results[1].(map[string]any)
	if first["id"] != "a" || first["result"].(map[string]any)["start"] != "2026-12-17" {
		t.Errorf("first %v", first)
	}
	if _, hasID := second["id"]; hasID || second["status"] != "unparsed" {
		t.Errorf("second %v", second)
	}

	// Items count one by one, so four don't fit in three free tries.
	batch.session = false
	batch.body = `{"items":[{"input":"mai"},{"input":"mai"},{"input":"mai"},{"input":"mai"}]}`
	if code, body, _ := do(t, server(0), batch); code != 429 {
		t.Errorf("anonymous batch: %d %v", code, body)
	}
}

func TestDescriptors(t *testing.T) {
	code, body, _ := do(t, server(0), call{method: http.MethodGet, path: "/v1/normalizers"})
	if code != 200 || len(body["normalizers"].([]any)) != 1 {
		t.Errorf("list: %d %v", code, body)
	}
	code, body, _ = do(t, server(0), call{method: http.MethodGet, path: "/v1/normalizers/datetime"})
	if code != 200 || body["id"] != "datetime" || body["options_schema"] == nil || body["result_schema"] == nil {
		t.Errorf("get: %d %v", code, body)
	}
	if code, _, _ = do(t, server(0), call{method: http.MethodGet, path: "/v1/normalizers/nope"}); code != 404 {
		t.Errorf("get unknown: %d", code)
	}
}
