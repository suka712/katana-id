package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HdrHistogram/hdrhistogram-go"
	"github.com/nats-io/nats.go"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/natsembed"
	"gitlab.com/nauri/katana-id/server/revbus"
)

const (
	ackSubject   = "katana.bench.acks"
	readySubject = "katana.bench.ready"
	benchIssuer  = "https://bench.katana.local"
	benchAud     = "bench"
)

type RevocationStats struct {
	Verifiers   int    `json:"verifiers"`
	Revocations int    `json:"revocations"`
	Rate        int    `json:"rate"` // revocations per second, fixed (open loop)
	Bus         string `json:"bus"`
	// Every (revocation, verifier) pair should report a refusal.
	Expected   int `json:"expected"`
	Missing    int `json:"missing"`     // never reported
	NotRefused int `json:"not_refused"` // reported, but the token still passed
	// PerVerifierUS: from when a revocation was due to go on the bus until one
	// verifier refused its token, for every (revocation, verifier) pair.
	PerVerifierUS LatencySummary `json:"per_verifier_us"`
	// FleetUS: until the last of the verifiers refused it, per revocation.
	FleetUS LatencySummary `json:"fleet_us"`
	// Raw HDR histograms (µs), V2 compressed, base64.
	PerVerifierHistogram string `json:"per_verifier_histogram"`
	FleetHistogram       string `json:"fleet_histogram"`
	Note                 string `json:"note,omitempty"`
}

// revokeCmd measures how fast a revocation reaches a fleet of verifiers. It
// runs -verifiers processes, each a Verifier following the revocation bus
// with every test token already checked and cached, then puts -revocations
// token revocations on the bus at a fixed rate. Each verifier reports the
// moment it refuses a revoked token; all run on this machine, so one clock
// times everything.
func revokeCmd(args []string) error {
	fs := flag.NewFlagSet("revoke", flag.ExitOnError)
	verifiers := fs.Int("verifiers", 50, "verifier processes")
	count := fs.Int("revocations", 1000, "revocations to send")
	rate := fs.Int("rate", 100, "revocations per second")
	natsURL := fs.String("nats", "", "a NATS server of the run's own; default: one inside this process, on a local port")
	label := fs.String("label", "dev-only", `"dev-only", or "headline" on the reference machines`)
	note := fs.String("note", "", "free text stored with the result")
	out := fs.String("out", "", "results directory (default <repo>/bench/results)")
	fs.Parse(args)
	if *verifiers <= 0 || *count <= 0 || *rate <= 0 {
		return errors.New("verifiers, revocations and rate must be positive")
	}

	bus := *natsURL
	if bus == "" {
		ns, err := natsembed.Start(natsembed.Options{Listen: "127.0.0.1:0", MaxMemory: 256 << 20})
		if err != nil {
			return err
		}
		defer ns.Close()
		bus = ns.URL()
	}
	nc, err := nats.Connect(bus, nats.Name("katana-bench"))
	if err != nil {
		return err
	}
	defer nc.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pub, err := revbus.NewPublisher(ctx, nc, revbus.StreamOptions{})
	if err != nil {
		return err
	}

	// Tokens, and the files the verifiers read them and the keys from.
	dir, err := os.MkdirTemp("", "katana-bench-revoke-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ring, err := agenttoken.NewKeyring(time.Hour)
	if err != nil {
		return err
	}
	runTime := time.Duration(float64(*count)/float64(*rate)*float64(time.Second)) + 10*time.Minute
	iss := &agenttoken.Issuer{Name: benchIssuer, Keys: ring, TTL: runTime}
	claims := make([]agenttoken.Claims, *count)
	var toks strings.Builder
	for i := range claims {
		tok, c, err := iss.Issue(agenttoken.Request{UserID: "bench-user-" + strconv.Itoa(i), AgentID: "bench-agent", Audience: benchAud, Scopes: []string{"bench:call"}, TaskID: "t" + strconv.Itoa(i)})
		if err != nil {
			return err
		}
		claims[i] = c
		toks.WriteString(tok + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "jwks.json"), ring.JWKS(), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "tokens.txt"), []byte(toks.String()), 0o600); err != nil {
		return err
	}

	// Acks: "<verifier> <revocation index> <unix ns> <refused 0|1>".
	acks := newAckTable(*count, *verifiers)
	ackSub, err := nc.Subscribe(ackSubject, func(m *nats.Msg) { acks.add(string(m.Data)) })
	if err != nil {
		return err
	}
	ackSub.SetPendingLimits(-1, -1)
	ready := make(chan struct{}, *verifiers)
	readySub, err := nc.Subscribe(readySubject, func(*nats.Msg) { ready <- struct{}{} })
	if err != nil {
		return err
	}
	defer readySub.Unsubscribe()

	run := randomRun()
	self, err := os.Executable()
	if err != nil {
		return err
	}
	fmt.Printf("starting %d verifiers on %s\n", *verifiers, bus)
	var procs []*exec.Cmd
	defer func() {
		for _, p := range procs {
			p.Process.Kill()
			p.Wait()
		}
	}()
	for i := range *verifiers {
		p := exec.CommandContext(ctx, self, "fleet-member", "-nats", bus, "-dir", dir, "-id", strconv.Itoa(i), "-run", run)
		p.Stderr = os.Stderr
		if err := p.Start(); err != nil {
			return err
		}
		procs = append(procs, p)
	}
	timeout := time.After(2 * time.Minute)
	for n := 0; n < *verifiers; n++ {
		select {
		case <-ready:
		case <-timeout:
			return fmt.Errorf("only %d of %d verifiers ready after 2 minutes", n, *verifiers)
		}
	}

	fmt.Printf("sending %d revocations at %d/s\n", *count, *rate)
	due := make([]time.Time, *count)
	var wg sync.WaitGroup
	start := time.Now().Add(100 * time.Millisecond)
	interval := time.Second / time.Duration(*rate)
	for i, c := range claims {
		due[i] = start.Add(time.Duration(i) * interval)
		time.Sleep(time.Until(due[i]))
		wg.Add(1)
		go func() { // open loop: a slow publish doesn't hold back the next
			defer wg.Done()
			r := agenttoken.Revocation{ID: run + "-" + strconv.Itoa(i), Kind: agenttoken.RevokeToken, JTI: c.ID, At: c.ExpiresAt}
			pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if err := pub.Publish(pctx, r); err != nil {
				fmt.Fprintf(os.Stderr, "publish %d: %v\n", i, err)
			}
		}()
	}
	wg.Wait()
	acks.wait(10 * time.Second)

	perVerifier, fleet := newHist(), newHist()
	s := &RevocationStats{Verifiers: *verifiers, Revocations: *count, Rate: *rate, Bus: map[bool]string{true: "NATS inside katana-bench, on a local port", false: *natsURL}[*natsURL == ""], Expected: *count * *verifiers, Note: *note}
	acks.mu.Lock()
	for i := range *count {
		var last int64
		complete := true
		for v := range *verifiers {
			a := acks.at[i][v]
			switch {
			case a.at == 0:
				s.Missing++
				complete = false
				continue
			case !a.refused:
				s.NotRefused++
			}
			us := max((a.at-due[i].UnixNano())/1000, 1)
			perVerifier.RecordValue(us)
			last = max(last, us)
		}
		if complete {
			fleet.RecordValue(last)
		}
	}
	acks.mu.Unlock()
	s.PerVerifierUS, s.FleetUS = summarize(perVerifier), summarize(fleet)
	enc := func(h *hdrhistogram.Histogram) string {
		b, _ := h.Encode(hdrhistogram.V2CompressedEncodingCookieBase)
		return string(b)
	}
	s.PerVerifierHistogram, s.FleetHistogram = enc(perVerifier), enc(fleet)

	res, err := newResult("revocation", *label)
	if err != nil {
		return err
	}
	res.Revocation = s
	path, err := res.save(*out)
	if err != nil {
		return err
	}
	fmt.Printf("%d of %d refusals reported, %d missing, %d not refused\n", s.Expected-s.Missing, s.Expected, s.Missing, s.NotRefused)
	for _, row := range []struct {
		name string
		l    LatencySummary
	}{{"per verifier", s.PerVerifierUS}, {"whole fleet", s.FleetUS}} {
		fmt.Printf("%-12s µs: p50 %d  p90 %d  p99 %d  p99.9 %d  max %d\n", row.name, row.l.P50, row.l.P90, row.l.P99, row.l.P999, row.l.Max)
	}
	fmt.Println("wrote", path)
	if s.NotRefused > 0 {
		return fmt.Errorf("%d revoked tokens still passed a check after their revocation applied", s.NotRefused)
	}
	return nil
}

type ack struct {
	at      int64
	refused bool
}

type ackTable struct {
	mu   sync.Mutex
	at   [][]ack // [revocation][verifier]
	left int
	done chan struct{}
}

func newAckTable(revocations, verifiers int) *ackTable {
	t := &ackTable{at: make([][]ack, revocations), left: revocations * verifiers, done: make(chan struct{})}
	for i := range t.at {
		t.at[i] = make([]ack, verifiers)
	}
	return t
}

func (t *ackTable) add(line string) {
	f := strings.Fields(line)
	if len(f) != 4 {
		return
	}
	v, err1 := strconv.Atoi(f[0])
	i, err2 := strconv.Atoi(f[1])
	at, err3 := strconv.ParseInt(f[2], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || i < 0 || i >= len(t.at) || v < 0 || v >= len(t.at[i]) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.at[i][v].at != 0 {
		return
	}
	t.at[i][v] = ack{at: at, refused: f[3] == "1"}
	if t.left--; t.left == 0 {
		close(t.done)
	}
}

// wait returns once every ack is in, or after grace without them.
func (t *ackTable) wait(grace time.Duration) {
	select {
	case <-t.done:
	case <-time.After(grace):
	}
}

// fleetMemberCmd is one verifier of the fleet (run by revokeCmd, not by hand).
func fleetMemberCmd(args []string) error {
	fs := flag.NewFlagSet("fleet-member", flag.ExitOnError)
	natsURL := fs.String("nats", "", "")
	dir := fs.String("dir", "", "")
	id := fs.Int("id", 0, "")
	run := fs.String("run", "", "")
	fs.Parse(args)

	data, err := os.ReadFile(filepath.Join(*dir, "jwks.json"))
	if err != nil {
		return err
	}
	keys, err := agenttoken.ParseJWKS(data)
	if err != nil {
		return err
	}
	v := agenttoken.NewVerifier(agenttoken.Config{Issuer: benchIssuer, Keys: keys})
	f, err := os.Open(filepath.Join(*dir, "tokens.txt"))
	if err != nil {
		return err
	}
	byJTI := map[string]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 8192), 8192)
	for sc.Scan() {
		c, err := v.Verify(sc.Text(), benchAud) // checks and caches it
		if err != nil {
			return fmt.Errorf("verifier %d: a test token failed before any revocation: %w", *id, err)
		}
		byJTI[c.ID] = sc.Text()
	}
	f.Close()

	nc, err := nats.Connect(*natsURL, nats.Name("katana-bench-verifier-"+strconv.Itoa(*id)))
	if err != nil {
		return err
	}
	defer nc.Close()
	prefix := *run + "-"
	me := strconv.Itoa(*id)
	follower, err := revbus.Follow(context.Background(), nc, v, func(r agenttoken.Revocation) {
		idx, ok := strings.CutPrefix(r.ID, prefix)
		tok := byJTI[r.JTI]
		if !ok || tok == "" {
			return // another run's
		}
		_, err := v.Verify(tok, benchAud)
		now := time.Now().UnixNano()
		refused := "0"
		if errors.Is(err, agenttoken.ErrRevoked) {
			refused = "1"
		}
		nc.Publish(ackSubject, []byte(me+" "+idx+" "+strconv.FormatInt(now, 10)+" "+refused))
	})
	if err != nil {
		return err
	}
	<-follower.Ready()
	nc.Publish(readySubject, []byte(me))
	nc.Flush()
	select {} // until the run kills it
}

func randomRun() string {
	b := make([]byte, 4)
	rand.Read(b)
	return fmt.Sprintf("run%x", b)
}
