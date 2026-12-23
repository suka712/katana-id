// katana-verifier checks agent tokens over HTTP for tools that can't use the
// Go library: run it next to the tool, or behind a proxy's auth check.
//
//	katana-verifier -issuer https://api.katanaid.com -jwks https://api.katanaid.com/.well-known/jwks.json -audience calendar
//
// -jwks may also be a file, which is read once (for benchmarks and tests).
//
// With -revocations it follows Katana's public feed of them, such as
// https://api.katanaid.com/v1/revocations; inside Katana's network, -nats
// follows the revocation bus instead. Either way it reads every revocation
// that still matters before it takes requests, then applies each new one as it
// comes. Without them, revoked tokens pass until they expire. If the source is
// unreachable for longer than -max-stale, it refuses every token (503,
// revocations_stale) rather than accept ones that may have been revoked
// meanwhile; the default, 0, keeps checking with what it has.
//
// With -policy it also decides whether a good token may do what is asked:
// the tool sends the action in Katana-Action and, if the rules need it, the
// resource in Katana-Resource as a JSON object. Requests the policy doesn't
// allow get 403 denied. SIGHUP reads the file again; if the new rules don't
// compile, the old ones stay in force.
//
// With -audit (and -nats) it records every answer as an audit event on the
// bus: the token's user, agent, task and id, the action and the rule that
// decided, and the outcome. katana-audit moves them into ClickHouse.
// Recording never holds up an answer; see package audit.
//
// Logs are JSON on standard error (LOG_LEVEL, LOG_FORMAT). With -metrics it
// serves Prometheus metrics. With OTEL_EXPORTER_OTLP_ENDPOINT set it traces
// a sample of requests, or those whose traceparent header says so.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	_ "net/http/pprof" // served only on -pprof
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/nats-io/nats.go/jetstream"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/audit"
	"gitlab.com/nauri/katana-id/server/internal/obs"
	"gitlab.com/nauri/katana-id/server/policy"
	"gitlab.com/nauri/katana-id/server/revbus"
)

func main() {
	addr := flag.String("addr", ":8090", "listen address")
	issuer := flag.String("issuer", "", "the issuer to trust (the iss claim)")
	jwks := flag.String("jwks", "", "the issuer's JWKS: an http(s) URL or a file")
	audience := flag.String("audience", "", "audience to check when a request names none")
	cacheSize := flag.Int("cache", 1<<20, "checked tokens to remember; negative turns the cache off")
	pprofAddr := flag.String("pprof", "", "serve Go profiles here, e.g. 127.0.0.1:6060 (off by default)")
	natsURL := flag.String("nats", "", "the revocation bus: NATS server URLs, comma-separated")
	feedURL := flag.String("revocations", "", "follow this feed of revocations over HTTPS rather than the bus")
	maxStale := flag.Duration("max-stale", 0, "refuse every token once revocations have been out of reach this long; 0 never does")
	policyFile := flag.String("policy", "", "rules deciding what each good token may do (see package policy); SIGHUP reloads")
	auditOn := flag.Bool("audit", false, "record every answer as an audit event on the bus (needs -nats)")
	node := flag.String("node", "", "this verifier's name in audit events (default: the host name)")
	metricsAddr := flag.String("metrics", "", "serve Prometheus metrics at /metrics here, e.g. :9464 (off by default)")
	flag.Parse()
	obs.SetupLogs(os.Stderr, "katana-verifier")
	if *pprofAddr != "" {
		go func() { slog.Error("pprof", "err", http.ListenAndServe(*pprofAddr, nil)) }() // DefaultServeMux: profiles only
	}
	if *issuer == "" || *jwks == "" || *auditOn && *natsURL == "" {
		flag.Usage()
		os.Exit(2)
	}

	flushTraces, err := obs.SetupTraces(context.Background(), "katana-verifier")
	if err != nil {
		obs.Fatal("traces", err)
	}
	metrics := obs.NewMetrics()

	stop := make(chan struct{})
	var keys agenttoken.KeySource
	if strings.HasPrefix(*jwks, "http://") || strings.HasPrefix(*jwks, "https://") {
		rk, err := agenttoken.NewRemoteKeys(context.Background(), *jwks)
		if err != nil {
			obs.Fatal("fetch JWKS", err)
		}
		go rk.RefreshEvery(5*time.Minute, stop, func(err error) { slog.Warn("refresh JWKS", "err", err) })
		keys = rk
	} else {
		data, err := os.ReadFile(*jwks)
		if err != nil {
			obs.Fatal("read JWKS", err)
		}
		set, err := agenttoken.ParseJWKS(data)
		if err != nil {
			obs.Fatal("read JWKS", err)
		}
		keys = set
	}

	v := agenttoken.NewVerifier(agenttoken.Config{Issuer: *issuer, Keys: keys, CacheSize: *cacheSize})
	go v.SweepEvery(time.Minute, stop)

	opts := []agenttoken.HandlerOption{agenttoken.WithStages(obs.Stages)}
	if *policyFile != "" {
		p, err := loadPolicy(*policyFile)
		if err != nil {
			obs.Fatal("policy", err)
		}
		live := policy.NewLive(p)
		go reloadOnHangup(*policyFile, live, stop)
		opts = append(opts, agenttoken.WithAuthorizer(live.Authorizer()))
	}
	var nc *nats.Conn
	if *natsURL != "" {
		var err error
		nc, err = nats.Connect(*natsURL, nats.Name("katana-verifier"), nats.MaxReconnects(-1))
		if err != nil {
			obs.Fatal("bus", err)
		}
	}
	var em *audit.Emitter
	record := metrics.Verified
	if *auditOn {
		em = startAudit(nc, *node)
		metrics.Emitter(em)
		record = recorder(em, *policyFile != "", metrics)
	}
	opts = append(opts, agenttoken.WithRecorder(record))
	verify := agenttoken.VerifyHandler(v, *audience, opts...)
	stale := func() time.Duration { return 0 }
	if nc != nil || *feedURL != "" {
		f := follow(nc, *feedURL, v, metrics.Applied, stop)
		stale = f.Down
		metrics.BusDown(f.Down)
		if *maxStale > 0 {
			verify = refuseWhenStale(verify, f, *maxStale)
		}
	}

	mux := http.NewServeMux()
	mux.Handle("/v1/verify", verify)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if d := stale(); *maxStale > 0 && d > *maxStale {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintf(w, "revocation bus unreachable for %s\n", d.Round(time.Second))
			return
		}
		w.Write([]byte("ok"))
	})
	srv := &http.Server{Addr: *addr, Handler: instrument(mux, metrics), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute}
	if *metricsAddr != "" {
		mux := http.NewServeMux()
		mux.Handle("GET /metrics", metrics.Handler())
		internal := &http.Server{Addr: *metricsAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
		go func() { obs.Fatal("metrics", internal.ListenAndServe()) }()
	}

	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(ctx) // the last answers, then the last events, then the bus
		if em != nil {
			st := em.Close(ctx)
			slog.Info("audit: stopped", "emitted", st.Emitted, "published", st.Published, "dropped", st.Dropped)
		}
		close(stop)
		if nc != nil {
			nc.Close()
		}
		flushTraces(ctx)
	}()
	slog.Info("listening", "addr", *addr, "issuer", *issuer, "metrics", *metricsAddr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		obs.Fatal("listen", err)
	}
	<-stopped // the last events are out
}

// instrument gives every request an id, metrics and a span. Checks are
// logged at debug level only: the audit log is their record.
func instrument(mux *http.ServeMux, m *obs.Metrics) http.Handler {
	return obs.HTTP{
		Metrics: m,
		Route: func(r *http.Request) string {
			_, path, ok := strings.Cut(r.Pattern, " ") // "GET /health"
			if !ok {
				return r.Pattern
			}
			return path
		},
		Quiet: map[string]bool{"/v1/verify": true, "/health": true},
	}.Wrap(mux)
}

func loadPolicy(path string) (*policy.Policy, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p, err := policy.Compile(string(src))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

func reloadOnHangup(path string, live *policy.Live, stop chan struct{}) {
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	for {
		select {
		case <-stop:
			return
		case <-hup:
			p, err := loadPolicy(path)
			if err != nil {
				slog.Error("policy: kept the rules in force", "err", err)
				continue
			}
			live.Set(p)
			slog.Info("policy: reloaded", "file", path)
		}
	}
}

func startAudit(nc *nats.Conn, node string) *audit.Emitter {
	if node == "" {
		h, err := os.Hostname()
		if err != nil {
			obs.Fatal("audit: name this verifier with -node", err)
		}
		node = h
	}
	node = strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, node)
	js, err := jetstream.New(nc)
	if err != nil {
		obs.Fatal("audit", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	em, err := audit.NewEmitter(ctx, js, audit.EmitterOptions{Node: node}, audit.StreamOptions{})
	if err != nil {
		obs.Fatal("audit", err)
	}
	slog.Info("audit: recording", "node", em.Node())
	return em
}

// recorder counts each answer and turns it into an event: a decide event
// when a policy judged a good token, a verify event otherwise.
func recorder(em *audit.Emitter, decides bool, m *obs.Metrics) func(*agenttoken.Outcome) {
	return func(o *agenttoken.Outcome) {
		m.Verified(o)
		e := audit.Event{Kind: audit.KindVerify, Outcome: o.Code, Audience: o.Audience, Rule: o.Rule, Trace: audit.TraceParent(o.Request.Context())}
		if c := o.Claims; c != nil {
			e.User, e.Agent, e.Task, e.TokenID = c.Subject, c.Actor.Subject, c.TaskID, c.ID
			if decides {
				e.Kind = audit.KindDecide
				e.Action = o.Request.Header.Get("Katana-Action")
			}
		}
		em.Emit(e)
	}
}

// follower hears of revocations: a revbus.Follower or a revbus.FeedFollower.
type follower interface {
	Ready() <-chan struct{}
	Applied() uint64
	Down() time.Duration
}

// follow follows the feed if there is one, or else the revocation bus, and
// waits until every revocation that still matters is applied: until then the
// verifier could accept a revoked token.
func follow(nc *nats.Conn, feedURL string, v *agenttoken.Verifier, onApply func(agenttoken.Revocation), stop chan struct{}) follower {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-stop
		cancel()
	}()
	var f follower
	if feedURL != "" {
		f = revbus.FollowFeed(ctx, feedURL, v, onApply)
	} else {
		bus, err := revbus.Follow(ctx, nc, v, onApply)
		if err != nil {
			obs.Fatal("revocation bus", err)
		}
		f = bus
	}
	select {
	case <-f.Ready():
		slog.Info("revocations: caught up", "applied", f.Applied())
	case <-time.After(30 * time.Second):
		obs.Fatal("revocations", errors.New("not caught up after 30s"))
	}
	return f
}

func refuseWhenStale(next http.Handler, f follower, limit time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.Down() > limit {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"active":false,"error":"revocations_stale"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}
