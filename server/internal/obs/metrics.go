package obs

import (
	"context"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/audit"
	"gitlab.com/nauri/katana-id/server/internal/limits"
)

// Metrics is one process's Prometheus metrics. Every label has a small, fixed
// set of values: never a user, an agent, a tool or a token.
type Metrics struct {
	reg     *prometheus.Registry
	started time.Time

	requests       *prometheus.CounterVec
	requestSeconds *prometheus.HistogramVec

	verifySeconds *prometheus.HistogramVec
	verified      *prometheus.CounterVec
	issued        *prometheus.CounterVec
	revoked       *prometheus.CounterVec
	applied       *prometheus.CounterVec
	lag           prometheus.Histogram
}

func newRegistry() *prometheus.Registry {
	r := prometheus.NewRegistry()
	r.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}), collectors.NewBuildInfoCollector())
	return r
}

// NewMetrics is for a process that serves tokens or checks: its requests,
// checks and revocations, and the Go runtime's own metrics.
func NewMetrics() *Metrics {
	m := &Metrics{
		reg:     newRegistry(),
		started: time.Now(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "katana_http_requests_total", Help: "HTTP requests answered.",
		}, []string{"route", "method", "status"}),
		requestSeconds: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "katana_http_request_duration_seconds", Help: "Time to answer an HTTP request.",
			Buckets: []float64{.0001, .00025, .0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 10},
		}, []string{"route"}),
		// A check takes well under a millisecond, so the buckets start at 1 µs.
		verifySeconds: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "katana_verify_duration_seconds",
			Help:    "Time to answer a verify request, from its handler starting to its answer written. cached: the token had been checked before.",
			Buckets: []float64{1e-6, 2.5e-6, 5e-6, 1e-5, 2.5e-5, 5e-5, 1e-4, 2.5e-4, 5e-4, .001, .002, .005, .01, .025, .1},
		}, []string{"cached"}),
		verified: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "katana_verifications_total", Help: "Verify requests answered, by result: ok, or the error code.",
		}, []string{"result"}),
		issued: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "katana_token_exchanges_total", Help: "Token requests answered, by result: ok (a token was issued), or the OAuth error.",
		}, []string{"result"}),
		revoked: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "katana_revocations_total", Help: "Revocations made here, by kind: token, grant, agent or user.",
		}, []string{"kind"}),
		applied: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "katana_revocations_applied_total", Help: "Revocations that took effect here, by kind, those made elsewhere included.",
		}, []string{"kind"}),
		lag: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "katana_revocation_lag_seconds",
			Help:    "From a revocation being recorded to it taking effect here. Those replayed at start-up aren't counted.",
			Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30},
		}),
	}
	m.reg.MustRegister(m.requests, m.requestSeconds, m.verifySeconds, m.verified, m.issued, m.revoked, m.applied, m.lag)
	// So that rates and alerts have a zero to start from.
	for _, r := range []string{"ok", "revoked", "expired"} {
		m.verified.WithLabelValues(r)
	}
	m.issued.WithLabelValues("ok")
	for _, k := range []string{agenttoken.RevokeToken, agenttoken.RevokeGrant, agenttoken.RevokeAgent, agenttoken.RevokeUser} {
		m.revoked.WithLabelValues(k)
	}
	return m
}

// Handler serves the metrics. Keep it off the public address.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{Registry: m.reg})
}

// Verified counts one verify request and describes it on its span, for
// agenttoken.WithRecorder.
func (m *Metrics) Verified(o *agenttoken.Outcome) {
	cached := "false"
	if o.Cached {
		cached = "true"
	}
	m.verifySeconds.WithLabelValues(cached).Observe(o.Took.Seconds())
	m.verified.WithLabelValues(o.Code).Inc()
	if span := trace.SpanFromContext(o.Request.Context()); span.IsRecording() {
		span.SetAttributes(attribute.String("katana.result", o.Code), attribute.Bool("katana.cached", o.Cached))
		if o.Claims != nil { // checked, so not whatever a stranger sent
			span.SetAttributes(attribute.String("katana.audience", o.Audience), attribute.String("katana.agent", o.Claims.Actor.Subject), attribute.String("katana.task", o.Claims.TaskID))
		}
	}
}

// Issued counts one token request, for agenttoken.WithExchangeRecorder.
func (m *Metrics) Issued(o *agenttoken.ExchangeOutcome) { m.issued.WithLabelValues(o.Code).Inc() }

// Revoked counts a revocation made here.
func (m *Metrics) Revoked(r agenttoken.Revocation) { m.revoked.WithLabelValues(r.Kind).Inc() }

// Applied counts a revocation taking effect here, for revbus.Follow.
func (m *Metrics) Applied(r agenttoken.Revocation) {
	m.applied.WithLabelValues(r.Kind).Inc()
	if made := time.UnixMilli(r.Made); r.Made > 0 && made.After(m.started) {
		m.lag.Observe(max(0, time.Since(made).Seconds()))
	}
}

// BusDown reports how long the revocation bus has been unreachable, 0 while
// it is up: revocations made meanwhile haven't reached this process.
func (m *Metrics) BusDown(down func() time.Duration) {
	m.reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "katana_revocation_bus_down_seconds", Help: "How long the revocation bus has been unreachable; 0 while it is up.",
	}, func() float64 { return down().Seconds() }))
}

// Limits reports what rate limits refuse, and how often Redis wasn't there to
// count with the other replicas.
func (m *Metrics) Limits(l *limits.Limiter) {
	refused := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "katana_rate_limited_total", Help: "Requests refused by a rate limit, by limit.",
	}, []string{"limit"})
	m.reg.MustRegister(refused)
	l.Refused = func(limit string) { refused.WithLabelValues(limit).Inc() }
	m.counter("katana_rate_limit_alone_total", "Rate limit counts this replica made by itself because Redis didn't answer.", nil, l.Alone)
}

// Feed reports how many verifiers follow the revocation feed here.
func (m *Metrics) Feed(open func() int) {
	m.reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "katana_revocation_feed_connections", Help: "Verifiers connected to the HTTPS revocation feed.",
	}, func() float64 { return float64(open()) }))
}

func (m *Metrics) counter(name, help string, labels prometheus.Labels, f func() uint64) {
	m.reg.MustRegister(prometheus.NewCounterFunc(prometheus.CounterOpts{Name: name, Help: help, ConstLabels: labels}, func() float64 { return float64(f()) }))
}

// Emitter reports an audit emitter's counts.
func (m *Metrics) Emitter(em *audit.Emitter) {
	const name, help = "katana_audit_events_total", "Audit events by what became of them here: emitted, published (the stream has them) or dropped."
	m.counter(name, help, prometheus.Labels{"state": "emitted"}, func() uint64 { return em.Stats().Emitted })
	m.counter(name, help, prometheus.Labels{"state": "published"}, func() uint64 { return em.Stats().Published })
	m.counter(name, help, prometheus.Labels{"state": "dropped"}, func() uint64 { return em.Stats().Dropped })
}

// NewIngesterMetrics is for katana-audit: its ingester's counts and backlog.
func NewIngesterMetrics(in *audit.Ingester) *Metrics {
	m := &Metrics{reg: newRegistry(), started: time.Now()}
	m.counter("katana_audit_stored_events_total", "Audit events ClickHouse has stored.", nil, func() uint64 { return in.Stats().Events })
	m.counter("katana_audit_inserts_total", "Inserts into ClickHouse that succeeded.", nil, func() uint64 { return in.Stats().Inserts })
	m.counter("katana_audit_insert_retries_total", "Inserts into ClickHouse that failed and were tried again.", nil, func() uint64 { return in.Stats().Retries })
	m.counter("katana_audit_bad_batches_total", "Batches dropped because they couldn't be read.", nil, func() uint64 { return in.Stats().BadBatches })
	var last atomic.Uint64
	m.reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "katana_audit_backlog_batches", Help: "Batches waiting on the stream for ClickHouse. The last known value while the bus is unreachable.",
	}, func() float64 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if n, err := in.Backlog(ctx); err == nil {
			last.Store(n)
		}
		return float64(last.Load())
	}))
	return m
}
