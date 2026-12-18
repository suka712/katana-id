package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/HdrHistogram/hdrhistogram-go"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"gitlab.com/nauri/katana-id/server/audit"
	"gitlab.com/nauri/katana-id/server/benchfmt"
	"gitlab.com/nauri/katana-id/server/internal/natsembed"
)

// auditCmd measures audit ingest: emitter processes send events at a fixed
// rate (open loop) through a NATS stream on disk, an ingester process moves
// them into ClickHouse, and at the end ClickHouse is asked what it holds.
// Every event sent must be stored exactly once.
//
//	katana-bench audit -clickhouse http://user:pass@127.0.0.1:8123/default -rate 500000 -duration 10m
func auditCmd(args []string) error {
	fs := flag.NewFlagSet("audit", flag.ExitOnError)
	dsn := fs.String("clickhouse", os.Getenv("KATANA_BENCH_CLICKHOUSE"), "ClickHouse: http://user:password@host:8123/database (or $KATANA_BENCH_CLICKHOUSE)")
	rate := fs.Int("rate", 500_000, "events per second, shared by the emitters")
	duration := fs.Duration("duration", time.Minute, "how long to send")
	emitters := fs.Int("emitters", 4, "emitter processes")
	backlog := fs.Int64("backlog", 8<<30, "bytes the stream may hold waiting for ClickHouse")
	natsURL := fs.String("nats", "", "use this NATS server instead of starting one")
	clickhouseWhere := fs.String("clickhouse-where", "local Docker container", "where ClickHouse runs, for the record")
	drainLimit := fs.Duration("drain", 5*time.Minute, "give up waiting for ClickHouse to catch up after this long without progress")
	ingestAfter := fs.Bool("ingest-after", false, "start the ingester only once sending is done: measures how fast it drains a backlog alone")
	label := fs.String("label", "dev-only", `"dev-only", or "headline" on the reference machines`)
	note := fs.String("note", "", "free text stored with the result")
	out := fs.String("out", "", "results directory (default <repo>/bench/results)")
	fs.Parse(args)
	if *dsn == "" {
		return errors.New("-clickhouse is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ch, err := audit.OpenClickHouse(*dsn)
	if err != nil {
		return err
	}
	chVersion, err := ch.Query(ctx, "SELECT version()")
	if err != nil {
		return fmt.Errorf("ClickHouse: %w", err)
	}
	if err := ch.Migrate(ctx); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	var kids children
	defer kids.stop()

	bus := *natsURL
	busNote := bus
	if bus == "" {
		dir, err := os.MkdirTemp("", "katana-bench-nats-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		k, err := kids.start(ctx, self, "audit-nats", "-store", dir, "-max-store", strconv.FormatInt(*backlog+(256<<20), 10))
		if err != nil {
			return err
		}
		var hello struct{ URL string }
		if err := k.next(&hello, 30*time.Second); err != nil {
			return fmt.Errorf("starting NATS: %w", err)
		}
		bus = hello.URL
		busNote = "NATS in its own process, stream on local disk"
	}
	nc, err := nats.Connect(bus)
	if err != nil {
		return err
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		return err
	}
	so := audit.StreamOptions{MaxBytes: *backlog}
	if err := audit.EnsureStream(ctx, js, so); err != nil {
		return err
	}

	var ingLast atomic.Pointer[audit.IngestStats]
	startIngest := func() error {
		ing, err := kids.start(ctx, self, "audit-ingest", "-nats", bus, "-clickhouse", *dsn, "-backlog", strconv.FormatInt(*backlog, 10))
		if err != nil {
			return err
		}
		var first audit.IngestStats
		if err := ing.next(&first, time.Minute); err != nil {
			return fmt.Errorf("starting the ingester: %w", err)
		}
		go func() {
			for {
				var st audit.IngestStats
				if ing.next(&st, time.Hour) != nil {
					return
				}
				ingLast.Store(&st)
			}
		}()
		return nil
	}
	if !*ingestAfter {
		if err := startIngest(); err != nil {
			return err
		}
	}

	run := randomRun()
	start := time.Now().Add(2 * time.Second)
	fmt.Printf("sending %d events/s for %s from %d emitters (run %s), into ClickHouse %s\n", *rate, *duration, *emitters, run, chVersion)
	var ems []*child
	for i := range *emitters {
		share := *rate / *emitters
		if i < *rate%*emitters {
			share++
		}
		k, err := kids.start(ctx, self, "audit-emit", "-nats", bus, "-node", fmt.Sprintf("bench-%s-%d", run, i),
			"-rate", strconv.Itoa(share), "-duration", duration.String(), "-start", strconv.FormatInt(start.UnixNano(), 10), "-backlog", strconv.FormatInt(*backlog, 10))
		if err != nil {
			return err
		}
		ems = append(ems, k)
	}

	// Watch the backlog while the emitters send.
	var peak atomic.Uint64
	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-t.C:
				if s, err := js.Stream(watchCtx, audit.Stream); err == nil {
					if b := s.CachedInfo().State.Bytes; b > peak.Load() {
						peak.Store(b)
					}
				}
			}
		}
	}()

	var results []emitResult
	for _, k := range ems {
		var r emitResult
		if err := k.next(&r, *duration+5*time.Minute); err != nil {
			return fmt.Errorf("emitter: %w", err)
		}
		results = append(results, r)
	}
	sent := time.Now()
	if *ingestAfter {
		if err := startIngest(); err != nil {
			return err
		}
		sent = time.Now()
	}
	s := &benchfmt.AuditStats{Rate: *rate, Duration: duration.String(), Emitters: *emitters, ClickHouse: chVersion + ", " + *clickhouseWhere, Bus: busNote, IngestAfter: *ingestAfter, Note: *note}
	emitHist := hdrhistogram.New(1, 10_000_000_000, 3)
	var nodes []string
	var lastSent time.Time
	var behind float64
	for _, r := range results {
		behind = max(behind, r.BehindMS)
		s.Sent += r.Stats.Emitted
		s.Dropped += r.Stats.Dropped
		nodes = append(nodes, "'"+r.Node+"'")
		if h, err := hdrhistogram.Decode([]byte(r.EmitHistogram)); err == nil {
			emitHist.Merge(h)
		}
		if f := time.Unix(0, r.Finished); f.After(lastSent) {
			lastSent = f
		}
	}
	s.SendSeconds = lastSent.Sub(start).Seconds()
	s.SentPerSecond = float64(s.Sent) / s.SendSeconds
	fmt.Printf("sent %d events in %.1fs (%.0f/s; at worst %.0f ms behind schedule), %d dropped by emitters; waiting for ClickHouse\n", s.Sent, s.SendSeconds, s.SentPerSecond, behind, s.Dropped)

	where := " WHERE node IN (" + strings.Join(nodes, ",") + ")"
	var stored uint64
	progress := time.Now()
	for stored < s.Sent-s.Dropped {
		if time.Since(progress) > *drainLimit {
			fmt.Printf("ClickHouse has %d of %d after %s without progress; recording what it has\n", stored, s.Sent-s.Dropped, *drainLimit)
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
		got, err := ch.Query(ctx, "SELECT count() FROM "+audit.Table+where)
		if err != nil {
			fmt.Println("count:", err)
			continue
		}
		n, _ := strconv.ParseUint(got, 10, 64)
		if n > stored {
			stored, progress = n, time.Now()
		}
	}
	s.DrainSeconds = time.Since(sent).Seconds()
	stopWatch()
	s.BacklogPeakBytes = peak.Load()

	// Distinct events, counted in slices: one exact count over hundreds of
	// millions of (node, seq) pairs needs more memory than a laptop's
	// ClickHouse has.
	const slices = 32
	for i := range slices {
		got, err := ch.Query(ctx, fmt.Sprintf("SELECT uniqExact(node, seq) FROM %s%s AND seq %% %d = %d", audit.Table, where, slices, i))
		if err != nil {
			return err
		}
		n, err := strconv.ParseUint(got, 10, 64)
		if err != nil {
			return fmt.Errorf("unexpected answer from ClickHouse: %q", got)
		}
		s.Unique += n
	}
	row, err := ch.Query(ctx, `SELECT count(), 0,
		quantilesTDigest(0.5, 0.9, 0.99, 0.999)(toUnixTimestamp64Micro(ingested) - toUnixTimestamp64Micro(time)),
		max(toUnixTimestamp64Micro(ingested) - toUnixTimestamp64Micro(time)),
		avg(toUnixTimestamp64Micro(ingested) - toUnixTimestamp64Micro(time)),
		toUnixTimestamp64Micro(max(ingested))
		FROM `+audit.Table+where)
	if err != nil {
		return err
	}
	f := strings.Split(row, "\t")
	if len(f) != 6 {
		return fmt.Errorf("unexpected answer from ClickHouse: %q", row)
	}
	s.Stored, _ = strconv.ParseUint(f[0], 10, 64)
	var q []float64
	json.Unmarshal([]byte(f[2]), &q)
	if len(q) == 4 {
		s.LagUS = benchfmt.LatencySummary{P50: int64(q[0]), P90: int64(q[1]), P99: int64(q[2]), P999: int64(q[3])}
	}
	s.LagUS.Max, _ = strconv.ParseInt(f[3], 10, 64)
	s.LagUS.Mean, _ = strconv.ParseFloat(f[4], 64)
	lastStored, _ := strconv.ParseInt(f[5], 10, 64)
	if s.Unique > 0 {
		s.StoredPerSecond = float64(s.Unique) / time.UnixMicro(lastStored).Sub(start).Seconds()
	}
	s.Lost = s.Sent - min(s.Sent, s.Unique)
	s.Duplicates = s.Stored - s.Unique
	s.EmitNS = summarize(emitHist)
	enc, _ := emitHist.Encode(hdrhistogram.V2CompressedEncodingCookieBase)
	s.EmitHistogram = string(enc)

	fmt.Printf("stored %d (%d unique): %d lost, %d duplicates; %.0f stored/s; backlog peak %.1f MB\n",
		s.Stored, s.Unique, s.Lost, s.Duplicates, s.StoredPerSecond, float64(s.BacklogPeakBytes)/1e6)
	fmt.Printf("lag from Emit to ClickHouse, ms: p50 %.0f  p99 %.0f  p99.9 %.0f  max %.0f\n",
		float64(s.LagUS.P50)/1e3, float64(s.LagUS.P99)/1e3, float64(s.LagUS.P999)/1e3, float64(s.LagUS.Max)/1e3)
	fmt.Printf("Emit call, ns: p50 %d  p99 %d  p99.9 %d\n", s.EmitNS.P50, s.EmitNS.P99, s.EmitNS.P999)
	time.Sleep(1500 * time.Millisecond) // one more progress line from the ingester
	if st := ingLast.Load(); st != nil && st.Events > 0 {
		fmt.Printf("ingester: %d inserts; per event %.0f ns inserting, %.0f ns reading; %d retries\n",
			st.Inserts, float64(st.InsertNanos)/float64(st.Events), float64(st.ReadNanos)/float64(st.Events), st.Retries)
		if *ingestAfter {
			fmt.Printf("drained %d events in %.1fs: %.0f/s\n", s.Unique, s.DrainSeconds, float64(s.Unique)/s.DrainSeconds)
		}
	}

	res, err := newResult("audit", *label)
	if err != nil {
		return err
	}
	res.Audit = s
	path, err := res.Save(*out)
	if err != nil {
		return err
	}
	fmt.Println("wrote", path)
	if s.Lost > 0 || s.Duplicates > 0 {
		return exitCode(4)
	}
	return nil
}

type emitResult struct {
	Node          string
	Stats         audit.Stats
	Finished      int64 // unix ns: the last event handed to Emit
	BehindMS      float64
	EmitHistogram string
}

// auditEmitCmd is one emitter process: it sends -rate events a second for
// -duration from -start, as a verifier would emit them, then reports.
func auditEmitCmd(args []string) error {
	fs := flag.NewFlagSet("audit-emit", flag.ExitOnError)
	bus := fs.String("nats", "", "NATS server")
	node := fs.String("node", "", "node name")
	rate := fs.Int("rate", 100_000, "events per second")
	duration := fs.Duration("duration", time.Minute, "how long")
	startNS := fs.Int64("start", 0, "unix ns to start at")
	backlog := fs.Int64("backlog", 8<<30, "stream size")
	fs.Parse(args)
	nc, err := nats.Connect(*bus, nats.Name("audit-emit "+*node))
	if err != nil {
		return err
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		return err
	}
	ctx := context.Background()
	em, err := audit.NewEmitter(ctx, js, audit.EmitterOptions{Node: *node}, audit.StreamOptions{MaxBytes: *backlog})
	if err != nil {
		return err
	}
	g := newEventGen(*node)
	start := time.Unix(0, *startNS)
	time.Sleep(time.Until(start))

	workers := runtime.GOMAXPROCS(0)
	total := int64(float64(*rate) * duration.Seconds())
	var wg sync.WaitGroup
	var mu sync.Mutex
	hist := hdrhistogram.New(1, 10_000_000_000, 3)
	var behind atomic.Int64
	for w := range workers {
		mine := total / int64(workers)
		if int64(w) < total%int64(workers) {
			mine++
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := rand.New(rand.NewPCG(uint64(w), uint64(*startNS)))
			h := hdrhistogram.New(1, 10_000_000_000, 3)
			per := float64(mine) / duration.Seconds() // events per second for this worker
			var done int64
			for done < mine {
				elapsed := time.Since(start)
				due := min(mine, int64(elapsed.Seconds()*per)+1)
				if late := elapsed - time.Duration(float64(done)/per*1e9); done < due && late > 0 && int64(late) > behind.Load() {
					behind.Store(int64(late))
				}
				for ; done < due; done++ {
					e := g.event(r)
					if done&63 == 0 {
						t := time.Now()
						em.Emit(e)
						h.RecordValue(max(1, time.Since(t).Nanoseconds()))
					} else {
						em.Emit(e)
					}
				}
				if done < mine {
					time.Sleep(time.Until(start.Add(time.Duration(float64(done) / per * 1e9))))
				}
			}
			mu.Lock()
			hist.Merge(h)
			mu.Unlock()
		}()
	}
	wg.Wait()
	finished := time.Now()
	cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	st := em.Close(cctx)
	enc, _ := hist.Encode(hdrhistogram.V2CompressedEncodingCookieBase)
	return json.NewEncoder(os.Stdout).Encode(emitResult{Node: em.Node(), Stats: st, Finished: finished.UnixNano(), BehindMS: float64(behind.Load()) / 1e6, EmitHistogram: string(enc)})
}

// eventGen makes plausible events: a mix of kinds and outcomes over many
// users, a thousand agents and a few tools.
type eventGen struct {
	users, agents, audiences, actions, rules, tasks, tokens []string
}

func newEventGen(seed string) *eventGen {
	r := rand.New(rand.NewPCG(1, uint64(len(seed))))
	g := &eventGen{}
	hex := func(n int) string {
		const digits = "0123456789abcdef"
		b := make([]byte, n)
		for i := range b {
			b[i] = digits[r.IntN(16)]
		}
		return string(b)
	}
	for range 100_000 {
		g.users = append(g.users, hex(8)+"-"+hex(4)+"-"+hex(4)+"-"+hex(4)+"-"+hex(12))
		g.tasks = append(g.tasks, "task-"+hex(10))
	}
	for i := range 1000 {
		g.agents = append(g.agents, "agent-"+strconv.Itoa(i))
	}
	for _, a := range []string{"calendar", "mail", "files", "payments", "crm", "tickets", "docs", "search"} {
		g.audiences = append(g.audiences, a)
		for _, verb := range []string{"read", "create", "update", "delete", "share", "send"} {
			g.actions = append(g.actions, a+"."+verb)
		}
	}
	for i := range 30 {
		g.rules = append(g.rules, "line "+strconv.Itoa(i+1))
	}
	for range 200_000 {
		g.tokens = append(g.tokens, hex(22))
	}
	return g
}

func (g *eventGen) event(r *rand.Rand) audit.Event {
	e := audit.Event{
		User: g.users[r.IntN(len(g.users))], Agent: g.agents[r.IntN(len(g.agents))],
		Audience: g.audiences[r.IntN(len(g.audiences))], Task: g.tasks[r.IntN(len(g.tasks))],
		TokenID: g.tokens[r.IntN(len(g.tokens))], Outcome: "ok",
	}
	switch k := r.IntN(100); {
	case k < 60:
		e.Kind = audit.KindVerify
		switch o := r.IntN(100); {
		case o < 3:
			e.Outcome = "expired"
		case o < 4:
			e.Outcome = "revoked"
		case o < 5:
			e.Outcome = "bad_signature"
		}
	case k < 90:
		e.Kind = audit.KindDecide
		e.Action = g.actions[r.IntN(len(g.actions))]
		e.Rule = g.rules[r.IntN(len(g.rules))]
		if r.IntN(5) == 0 {
			e.Outcome = "denied"
		}
	case k < 98:
		e.Kind = audit.KindIssue
	default:
		e.Kind = audit.KindRevoke
	}
	return e
}

// auditNATSCmd runs NATS with JetStream on disk in its own process, so the
// bus doesn't share a garbage collector with the emitters, and prints its
// address. It stops when its standard input closes.
func auditNATSCmd(args []string) error {
	fs := flag.NewFlagSet("audit-nats", flag.ExitOnError)
	dir := fs.String("store", "", "directory for the stream")
	maxStore := fs.Int64("max-store", 8<<30, "bytes of disk JetStream may use")
	fs.Parse(args)
	ns, err := natsembed.Start(natsembed.Options{Listen: "127.0.0.1:0", StoreDir: *dir, MaxStore: *maxStore})
	if err != nil {
		return err
	}
	defer ns.Close()
	json.NewEncoder(os.Stdout).Encode(map[string]string{"url": ns.URL()})
	io.Copy(io.Discard, os.Stdin)
	return nil
}

// auditIngestCmd runs the ingester in its own process, printing its counts
// every second. It stops when its standard input closes.
func auditIngestCmd(args []string) error {
	fs := flag.NewFlagSet("audit-ingest", flag.ExitOnError)
	bus := fs.String("nats", "", "NATS server")
	dsn := fs.String("clickhouse", "", "ClickHouse")
	backlog := fs.Int64("backlog", 8<<30, "stream size")
	fs.Parse(args)
	nc, err := nats.Connect(*bus, nats.Name("audit-ingest"))
	if err != nil {
		return err
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		return err
	}
	ch, err := audit.OpenClickHouse(*dsn)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in, err := audit.NewIngester(ctx, js, ch, audit.IngesterOptions{}, audit.StreamOptions{MaxBytes: *backlog})
	if err != nil {
		return err
	}
	go func() { io.Copy(io.Discard, os.Stdin); cancel() }()
	done := make(chan error, 1)
	go func() { done <- in.Run(ctx) }()
	enc := json.NewEncoder(os.Stdout)
	t := time.NewTicker(time.Second)
	defer t.Stop()
	enc.Encode(in.Stats())
	for {
		select {
		case <-t.C:
			enc.Encode(in.Stats())
		case <-done:
			return nil
		}
	}
}

// children are the processes a run starts; stop ends them all.
type children struct{ list []*child }

type child struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	lines *bufio.Scanner
	mu    sync.Mutex
}

func (c *children) start(ctx context.Context, self string, args ...string) (*child, error) {
	cmd := exec.CommandContext(ctx, self, args...)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	k := &child{cmd: cmd, stdin: in, lines: bufio.NewScanner(out)}
	k.lines.Buffer(make([]byte, 1<<20), 16<<20)
	c.list = append(c.list, k)
	return k, nil
}

// next reads the child's next JSON line into v.
func (k *child) next(v any, timeout time.Duration) error {
	got := make(chan error, 1)
	go func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		if !k.lines.Scan() {
			got <- fmt.Errorf("%s exited: %v", k.cmd.Args[1], k.lines.Err())
			return
		}
		got <- json.Unmarshal(k.lines.Bytes(), v)
	}()
	select {
	case err := <-got:
		return err
	case <-time.After(timeout):
		return fmt.Errorf("%s: nothing after %s", k.cmd.Args[1], timeout)
	}
}

// stop closes each child's input, which asks it to finish, newest first, and
// kills any still running after ten seconds.
func (c *children) stop() {
	for i := len(c.list) - 1; i >= 0; i-- {
		k := c.list[i]
		k.stdin.Close()
		done := make(chan struct{})
		go func() { k.cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			k.cmd.Process.Kill()
			<-done
		}
	}
}
