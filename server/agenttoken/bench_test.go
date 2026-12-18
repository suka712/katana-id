package agenttoken

import (
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// The micro benchmarks behind the headline numbers. They run on every core
// (b.RunParallel) and report checks/s: total throughput, not per core.
// bench/README.md says how they are run and recorded.

const benchTokens = 10_000

func benchSetup(b *testing.B, cacheSize int) (*Verifier, []string) {
	ring, err := NewKeyring(time.Hour)
	if err != nil {
		b.Fatal(err)
	}
	iss := &Issuer{Name: testIssuer, Keys: ring}
	toks := make([]string, benchTokens)
	for i := range toks {
		toks[i], _, err = iss.Issue(Request{UserID: "user-" + strconv.Itoa(i), AgentID: "agent-" + strconv.Itoa(i%100), Audience: "calendar", Scopes: []string{"events:create"}, TaskID: "task-" + strconv.Itoa(i)})
		if err != nil {
			b.Fatal(err)
		}
	}
	return NewVerifier(Config{Issuer: testIssuer, Keys: ring, CacheSize: cacheSize}), toks
}

func runChecks(b *testing.B, v *Verifier, toks []string) {
	var start atomic.Int64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := int(start.Add(997)) // each goroutine starts at a different token
		for pb.Next() {
			if _, err := v.Verify(toks[i%len(toks)], "calendar"); err != nil {
				b.Error(err)
				return
			}
			i++
		}
	})
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "checks/s")
}

// BenchmarkVerifyCached: every token has been checked before.
func BenchmarkVerifyCached(b *testing.B) {
	v, toks := benchSetup(b, 0)
	for _, t := range toks {
		v.Verify(t, "calendar")
	}
	runChecks(b, v, toks)
}

// BenchmarkVerifyCold: no cache, so every check verifies the signature.
func BenchmarkVerifyCold(b *testing.B) {
	v, toks := benchSetup(b, -1)
	runChecks(b, v, toks)
}

// BenchmarkIssue: signing tokens, the issuer's share of a token exchange.
func BenchmarkIssue(b *testing.B) {
	ring, _ := NewKeyring(time.Hour)
	iss := &Issuer{Name: testIssuer, Keys: ring}
	req := Request{UserID: "user-1", AgentID: "agent-1", Audience: "calendar", Scopes: []string{"events:create"}, TaskID: "task-1"}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, _, err := iss.Issue(req); err != nil {
				b.Error(err)
				return
			}
		}
	})
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "tokens/s")
}
