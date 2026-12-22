package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/obs"
)

type discard struct{ h http.Header }

func (d discard) Header() http.Header         { return d.h }
func (d discard) Write(b []byte) (int, error) { return len(b), nil }
func (d discard) WriteHeader(int)             {}

// BenchmarkVerifyHandler is one cached verify through the HTTP handler, with
// no network: bare, then with metrics, request ids and (unsampled) tracing.
func BenchmarkVerifyHandler(b *testing.B) {
	old := slog.Default()
	defer slog.SetDefault(old)
	obs.SetupLogs(io.Discard, "bench")
	ring, _ := agenttoken.NewKeyring(time.Hour)
	iss := &agenttoken.Issuer{Name: testIssuer, Keys: ring}
	tok, _, err := iss.Issue(agenttoken.Request{UserID: "u1", AgentID: "scheduler-7", Audience: "calendar", Scopes: []string{"events:create"}, TaskID: "t1"})
	if err != nil {
		b.Fatal(err)
	}
	v := agenttoken.NewVerifier(agenttoken.Config{Issuer: testIssuer, Keys: ring})
	m := obs.NewMetrics()
	mux := http.NewServeMux()
	mux.Handle("/v1/verify", agenttoken.VerifyHandler(v, "calendar", agenttoken.WithStages(obs.Stages), agenttoken.WithRecorder(m.Verified)))
	for _, c := range []struct {
		name string
		h    http.Handler
	}{{"bare", agenttoken.VerifyHandler(v, "calendar")}, {"observed", instrument(mux, m)}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				r := httptest.NewRequest("POST", "/v1/verify", nil)
				r.Header.Set("Authorization", "Bearer "+tok)
				for pb.Next() {
					c.h.ServeHTTP(discard{http.Header{}}, r)
				}
			})
		})
	}
}
