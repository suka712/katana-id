// katana-audit moves audit events from the bus into ClickHouse: every token
// issued, checked, allowed or denied, as katana-verifier -audit records them.
//
//	katana-audit -nats nats://bus.internal:4222 -clickhouse http://katana:secret@clickhouse.internal:8123/katana
//
// Run one per bus. It creates the stream, its consumer and the table if
// they don't exist. A batch leaves the stream only once ClickHouse has it,
// so stopping, restarting, or losing ClickHouse for a while delays events
// and loses none; see package audit. On -addr, GET /health answers 200 while
// ClickHouse takes inserts, and GET /metrics has Prometheus metrics. Logs and
// traces are set up as katana-verifier's are.
package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"gitlab.com/nauri/katana-id/server/audit"
	"gitlab.com/nauri/katana-id/server/internal/obs"
)

func main() {
	natsURL := flag.String("nats", "", "the bus: NATS server URLs, comma-separated")
	dsn := flag.String("clickhouse", os.Getenv("KATANA_CLICKHOUSE"), "http(s)://user:password@host:8123/database (or $KATANA_CLICKHOUSE)")
	backlog := flag.Int64("backlog", 1<<30, "bytes the stream may hold for ClickHouse, if this creates it")
	addr := flag.String("addr", "127.0.0.1:8091", "serve /health and /metrics here; empty for none")
	flag.Parse()
	obs.SetupLogs(os.Stderr, "katana-audit")
	if *natsURL == "" || *dsn == "" {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	flushTraces, err := obs.SetupTraces(ctx, "katana-audit")
	if err != nil {
		obs.Fatal("traces", err)
	}
	ch, err := audit.OpenClickHouse(*dsn)
	if err != nil {
		obs.Fatal("ClickHouse", err)
	}
	if err := ch.Ping(ctx); err != nil {
		obs.Fatal("ClickHouse", err)
	}
	nc, err := nats.Connect(*natsURL, nats.Name("katana-audit"), nats.MaxReconnects(-1))
	if err != nil {
		obs.Fatal("bus", err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		obs.Fatal("bus", err)
	}
	in, err := audit.NewIngester(ctx, js, ch, audit.IngesterOptions{}, audit.StreamOptions{MaxBytes: *backlog})
	if err != nil {
		obs.Fatal("start", err)
	}
	metrics := obs.NewIngesterMetrics(in)

	if *addr != "" {
		go func() {
			mux := http.NewServeMux()
			mux.Handle("GET /metrics", metrics.Handler())
			mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
				if err := ch.Ping(r.Context()); err != nil {
					http.Error(w, "ClickHouse: "+err.Error(), http.StatusServiceUnavailable)
					return
				}
				w.Write([]byte("ok"))
			})
			srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
			slog.Error("health and metrics", "err", srv.ListenAndServe())
		}()
	}
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		var last audit.IngestStats
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				st := in.Stats()
				slog.Info("the last minute", "stored", st.Events-last.Events, "stored_in_all", st.Events, "retries", st.Retries-last.Retries, "bad_batches", st.BadBatches-last.BadBatches)
				last = st
			}
		}
	}()
	slog.Info("ingesting", "database", ch.Database())
	err = in.Run(ctx)
	fctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	flushTraces(fctx)
	if err != nil && ctx.Err() == nil {
		obs.Fatal("ingest", err)
	}
	slog.Info("stopped", "stored", in.Stats().Events)
}
