// katana-audit moves audit events from the bus into ClickHouse: every token
// issued, checked, allowed or denied, as katana-verifier -audit records them.
//
//	katana-audit -nats nats://bus.internal:4222 -clickhouse http://katana:secret@clickhouse.internal:8123/katana
//
// Run one per bus. It creates the stream, its consumer and the table if
// they don't exist. A batch leaves the stream only once ClickHouse has it,
// so stopping, restarting, or losing ClickHouse for a while delays events
// and loses none; see package audit. GET /health on -addr answers 200 while
// ClickHouse takes inserts.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"gitlab.com/nauri/katana-id/server/audit"
)

func main() {
	natsURL := flag.String("nats", "", "the bus: NATS server URLs, comma-separated")
	dsn := flag.String("clickhouse", os.Getenv("KATANA_CLICKHOUSE"), "http(s)://user:password@host:8123/database (or $KATANA_CLICKHOUSE)")
	backlog := flag.Int64("backlog", 1<<30, "bytes the stream may hold for ClickHouse, if this creates it")
	addr := flag.String("addr", "127.0.0.1:8091", "serve /health here; empty for none")
	flag.Parse()
	if *natsURL == "" || *dsn == "" {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	ch, err := audit.OpenClickHouse(*dsn)
	if err != nil {
		log.Fatal(err)
	}
	if err := ch.Ping(ctx); err != nil {
		log.Fatalf("ClickHouse: %v", err)
	}
	nc, err := nats.Connect(*natsURL, nats.Name("katana-audit"), nats.MaxReconnects(-1))
	if err != nil {
		log.Fatalf("bus: %v", err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		log.Fatal(err)
	}
	in, err := audit.NewIngester(ctx, js, ch, audit.IngesterOptions{}, audit.StreamOptions{MaxBytes: *backlog})
	if err != nil {
		log.Fatal(err)
	}

	if *addr != "" {
		go func() {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
				if err := ch.Ping(r.Context()); err != nil {
					http.Error(w, "ClickHouse: "+err.Error(), http.StatusServiceUnavailable)
					return
				}
				w.Write([]byte("ok"))
			})
			srv := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
			log.Println(srv.ListenAndServe())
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
				log.Printf("audit: %d events stored in the last minute (%d in all), %d retries, %d bad batches",
					st.Events-last.Events, st.Events, st.Retries-last.Retries, st.BadBatches)
				last = st
			}
		}
	}()
	log.Printf("katana-audit: from %s into ClickHouse database %s", *natsURL, ch.Database())
	if err := in.Run(ctx); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
	st := in.Stats()
	log.Printf("katana-audit: stopped after storing %d events", st.Events)
}
