package obs

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"gitlab.com/nauri/katana-id/server/internal/httputil"
)

// setup captures logs and spans.
func setup(t *testing.T) (*bytes.Buffer, *tracetest.InMemoryExporter) {
	t.Helper()
	logs := &bytes.Buffer{}
	old := slog.Default()
	SetupLogs(logs, "test")
	t.Cleanup(func() { slog.SetDefault(old) })
	spans := tracetest.NewInMemoryExporter()
	oldTP := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans)))
	t.Cleanup(func() { otel.SetTracerProvider(oldTP) })
	return logs, spans
}

func serve(m *Metrics, public bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/things/{id}", func(w http.ResponseWriter, r *http.Request) {
		slog.InfoContext(r.Context(), "inside")
		httputil.NewProblem(404, "not_found", "").Write(w, httputil.RequestID(r))
	})
	mux.HandleFunc("/panics", func(http.ResponseWriter, *http.Request) { panic("boom") })
	mux.HandleFunc("/quiet", func(http.ResponseWriter, *http.Request) {})
	return HTTP{Metrics: m, Public: public, Route: func(r *http.Request) string { return r.Pattern }, Quiet: map[string]bool{"/quiet": true}}.Wrap(mux)
}

func scrape(t *testing.T, m *Metrics) string {
	t.Helper()
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != 200 {
		t.Fatalf("metrics: %d %s", w.Code, w.Body)
	}
	return w.Body.String()
}

func TestOneIDInTheAnswerTheLogsAndTheTrace(t *testing.T) {
	logs, spans := setup(t)
	m := NewMetrics()
	r := httptest.NewRequest("GET", "/things/42?token=hunter2", nil)
	r.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	serve(m, true).ServeHTTP(w, r)

	id := w.Header().Get("X-Request-Id")
	var body struct {
		RequestID string `json:"request_id"`
	}
	json.Unmarshal(w.Body.Bytes(), &body)
	if id == "" || body.RequestID != id {
		t.Fatalf("header id %q, body id %q", id, body.RequestID)
	}
	if n := len(spans.GetSpans()); n != 1 {
		t.Fatalf("%d spans", n)
	}
	span := spans.GetSpans()[0]
	if span.Name != "GET /things/{id}" {
		t.Errorf("span named %q", span.Name)
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("logs:\n%s", logs)
	}
	for _, line := range lines {
		var l map[string]any
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatalf("not JSON: %s", line)
		}
		if l["request_id"] != id || l["trace_id"] != span.SpanContext.TraceID().String() || l["service"] != "test" {
			t.Errorf("line without the request's ids: %s", line)
		}
	}
	for _, secret := range []string{"hunter2", "secret-token", "/things/42"} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("%q is in the logs", secret)
		}
	}
	if out := scrape(t, m); !strings.Contains(out, `katana_http_requests_total{method="GET",route="/things/{id}",status="404"} 1`) {
		t.Errorf("not counted by its route:\n%s", out)
	}
}

func TestPanicIsALogged500(t *testing.T) {
	logs, _ := setup(t)
	w := httptest.NewRecorder()
	serve(NewMetrics(), true).ServeHTTP(w, httptest.NewRequest("GET", "/panics", nil))
	if w.Code != 500 || !strings.Contains(logs.String(), "boom") || !strings.Contains(logs.String(), "http_test.go") {
		t.Fatalf("%d\n%s", w.Code, logs)
	}
}

func TestQuietRoutesAndUnknownPaths(t *testing.T) {
	logs, _ := setup(t)
	m := NewMetrics()
	h := serve(m, true)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/quiet", nil))
	if logs.Len() != 0 {
		t.Errorf("a quiet route was logged: %s", logs)
	}
	for _, p := range []string{"/wp-admin", "/.env"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("BREW", p, nil))
	}
	if out := scrape(t, m); !strings.Contains(out, `katana_http_requests_total{method="other",route="unmatched",status="404"} 2`) {
		t.Errorf("scanners make their own series:\n%s", out)
	}
}

func TestCallersTraceIsJoinedOnlyInside(t *testing.T) {
	const parent = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	for _, public := range []bool{false, true} {
		_, spans := setup(t)
		r := httptest.NewRequest("GET", "/quiet", nil)
		r.Header.Set("Traceparent", parent)
		serve(NewMetrics(), public).ServeHTTP(httptest.NewRecorder(), r)
		s := spans.GetSpans()[0]
		joined := s.SpanContext.TraceID().String() == "0af7651916cd43dd8448eb211c80319c"
		if joined == public || public && len(s.Links) != 1 {
			t.Errorf("public %v: joined %v, %d links", public, joined, len(s.Links))
		}
	}
}

func TestRequestIDsFromOutside(t *testing.T) {
	setup(t)
	h := serve(NewMetrics(), true)
	for sent, kept := range map[string]bool{"lb-1234567890": true, "short": false, "has space in it": false, strings.Repeat("a", 65): false, "x\"y{}12345": false} {
		r := httptest.NewRequest("GET", "/quiet", nil)
		r.Header.Set("X-Request-Id", sent)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := w.Header().Get("X-Request-Id"); (got == sent) != kept || got == "" {
			t.Errorf("sent %q, got %q", sent, got)
		}
	}
}
