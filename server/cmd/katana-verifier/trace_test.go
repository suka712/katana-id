package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/audit"
	"gitlab.com/nauri/katana-id/server/internal/natsembed"
	"gitlab.com/nauri/katana-id/server/internal/obs"
	"gitlab.com/nauri/katana-id/server/policy"
)

const testIssuer = "https://test.katana.local"

// One verify request is one trace, from the HTTP call to its row in
// ClickHouse: through the check, the policy, the audit batch on NATS and the
// ingester. Needs TEST_CLICKHOUSE_URL; it uses a database of its own there.
func TestOneTraceEndToEnd(t *testing.T) {
	dsn := os.Getenv("TEST_CLICKHOUSE_URL")
	if dsn == "" {
		t.Skip("TEST_CLICKHOUSE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	spans := tracetest.NewInMemoryExporter()
	old := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans), sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.NeverSample()))))
	defer otel.SetTracerProvider(old)

	admin, err := audit.OpenClickHouse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"DROP DATABASE IF EXISTS katana_trace_test SYNC", "CREATE DATABASE katana_trace_test"} {
		if err := admin.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	ch, err := audit.OpenClickHouse(dsn[:strings.LastIndex(dsn, "/")] + "/katana_trace_test")
	if err != nil {
		t.Fatal(err)
	}
	ns, err := natsembed.Start(natsembed.Options{MaxStore: 256 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer ns.Close()
	nc, err := ns.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, _ := jetstream.New(nc)
	so := audit.StreamOptions{MaxBytes: 64 << 20}
	em, err := audit.NewEmitter(ctx, js, audit.EmitterOptions{Node: "trace-test", FlushEvery: 20 * time.Millisecond}, so)
	if err != nil {
		t.Fatal(err)
	}
	in, err := audit.NewIngester(ctx, js, ch, audit.IngesterOptions{FlushEvery: 50 * time.Millisecond}, so)
	if err != nil {
		t.Fatal(err)
	}
	ictx, stopIngest := context.WithCancel(ctx)
	ingested := make(chan struct{})
	go func() { in.Run(ictx); close(ingested) }()

	ring, err := agenttoken.NewKeyring(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	iss := &agenttoken.Issuer{Name: testIssuer, Keys: ring}
	tok, _, err := iss.Issue(agenttoken.Request{UserID: "u1", AgentID: "scheduler-7", Audience: "calendar", Scopes: []string{"events:create"}, TaskID: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	rules, err := policy.Compile("allow events.create\n")
	if err != nil {
		t.Fatal(err)
	}
	m := obs.NewMetrics()
	mux := http.NewServeMux()
	mux.Handle("/v1/verify", agenttoken.VerifyHandler(agenttoken.NewVerifier(agenttoken.Config{Issuer: testIssuer, Keys: ring}), "calendar",
		agenttoken.WithStages(obs.Stages), agenttoken.WithAuthorizer(policy.NewLive(rules).Authorizer()), agenttoken.WithRecorder(recorder(em, true, m))))
	h := instrument(mux, m)
	ask := func(traceparent string) {
		r := httptest.NewRequest("POST", "/v1/verify", nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		r.Header.Set("Katana-Action", "events.create")
		if traceparent != "" {
			r.Header.Set("Traceparent", traceparent)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("verify: %d %s", w.Code, w.Body)
		}
	}
	const traceID = "0af7651916cd43dd8448eb211c80319c"
	ask("00-" + traceID + "-b7ad6b7169203331-01") // the tool traces this one
	ask("")                                       // and not this one

	for i := 0; in.Stats().Events < 2; i++ {
		if i == 500 {
			t.Fatalf("never stored: %+v", in.Stats())
		}
		time.Sleep(20 * time.Millisecond)
	}
	em.Close(ctx)
	stopIngest()
	<-ingested

	byID := map[string]tracetest.SpanStub{}
	for _, s := range spans.GetSpans() {
		if s.SpanContext.TraceID().String() != traceID {
			t.Errorf("%q is in another trace", s.Name)
		}
		byID[s.SpanContext.SpanID().String()] = s
	}
	got := map[string]string{}
	for _, s := range byID {
		parent := "the tool"
		if p, ok := byID[s.Parent.SpanID().String()]; ok {
			parent = p.Name
			if s.StartTime.Before(p.StartTime.Add(-time.Millisecond)) {
				t.Errorf("%q starts before its parent %q", s.Name, p.Name)
			}
		}
		got[s.Name] = parent
	}
	want := map[string]string{
		"POST /v1/verify":     "the tool",
		"check":               "POST /v1/verify",
		"decide":              "POST /v1/verify",
		"audit publish":       "POST /v1/verify",
		"audit store":         "audit publish",
		"INSERT audit_events": "audit store",
	}
	for name, parent := range want {
		if got[name] != parent {
			t.Errorf("%q is under %q, want %q", name, got[name], parent)
		}
	}
	if len(byID) != len(want) {
		t.Errorf("%d spans, want %d: %v", len(byID), len(want), got)
	}
}
