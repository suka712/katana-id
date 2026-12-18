package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/audit"
	"gitlab.com/nauri/katana-id/server/internal/natsembed"
	"gitlab.com/nauri/katana-id/server/revbus"
)

// verifier is a katana-verifier process under test.
type verifier struct {
	addr  string
	token string // good for audience calendar, user u1, agent scheduler-7
	rules string // the -policy file
	cmd   *exec.Cmd
	logs  *lockedBuffer
}

// startVerifier builds and runs the binary with a policy file and args.
func startVerifier(t *testing.T, policySrc string, args ...string) *verifier {
	t.Helper()
	if testing.Short() {
		t.Skip("builds and runs the binary")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "katana-verifier")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	key, err := agenttoken.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	jwks := filepath.Join(dir, "jwks.json")
	rules := filepath.Join(dir, "rules.policy")
	writeFile(t, jwks, string(agenttoken.MarshalJWKS(key)))
	writeFile(t, rules, policySrc)

	ring, err := agenttoken.NewKeyringWith(key, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	iss := &agenttoken.Issuer{Name: "https://test.katana.local", Keys: ring}
	tok, _, err := iss.Issue(agenttoken.Request{UserID: "u1", AgentID: "scheduler-7", Audience: "calendar", Scopes: []string{"events:create"}, TaskID: "t1"})
	if err != nil {
		t.Fatal(err)
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	logs := &lockedBuffer{}
	cmd := exec.Command(bin, append([]string{"-addr", addr, "-issuer", iss.Name, "-jwks", jwks, "-audience", "calendar", "-policy", rules}, args...)...)
	cmd.Stdout, cmd.Stderr = logs, logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Signal(syscall.SIGTERM)
		cmd.Wait()
		if t.Failed() {
			t.Logf("verifier log:\n%s", logs.String())
		}
	})
	for i := 0; ; i++ {
		if r, err := http.Get("http://" + addr + "/health"); err == nil {
			r.Body.Close()
			break
		}
		if i == 200 {
			t.Fatal("verifier never came up")
		}
		time.Sleep(50 * time.Millisecond)
	}
	return &verifier{addr: addr, token: tok, rules: rules, cmd: cmd, logs: logs}
}

func writeFile(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// ask sends one verify request and returns the status, the Katana-Rule
// header and the body.
func (v *verifier) ask(t *testing.T, token, action, resource string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", "http://"+v.addr+"/v1/verify", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Katana-Action", action)
	if resource != "" {
		req.Header.Set("Katana-Resource", resource)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, fmt.Sprintf("%s %s", res.Header.Get("Katana-Rule"), b)
}

// TestPolicy runs the real binary: a good token is allowed or denied by the
// -policy file, and SIGHUP puts new rules in force unless they don't compile.
func TestPolicy(t *testing.T) {
	v := startVerifier(t, "allow events.create if resource.calendar == user\n")
	cmd, logs, rules := v.cmd, v.logs, v.rules
	write := func(path, s string) { writeFile(t, path, s) }
	ask := func(action, resource string) (int, string) { return v.ask(t, v.token, action, resource) }
	expect := func(action, resource string, status int, has string) {
		t.Helper()
		if code, body := ask(action, resource); code != status || !strings.Contains(body, has) {
			t.Fatalf("%s %s: got %d %s, want %d with %s", action, resource, code, body, status, has)
		}
	}
	expect("events.create", `{"calendar":"u1"}`, 200, `line 1 {"active":true,"sub":"u1"`)
	expect("events.create", `{"calendar":"u2"}`, 403, `{"active":false,"error":"denied","rule":""}`)
	expect("events.delete", `{"calendar":"u1"}`, 403, "denied")
	expect("", "", 400, "invalid_request")

	reload := func(src, logLine string) {
		t.Helper()
		write(rules, src)
		cmd.Process.Signal(syscall.SIGHUP)
		for i := 0; !strings.Contains(logs.String(), logLine); i++ {
			if i == 100 {
				t.Fatalf("no %q in the log", logLine)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	reload("allow events.*\ndeny events.delete if resource.calendar != user\n", "policy: reloaded")
	expect("events.delete", `{"calendar":"u1"}`, 200, "line 1")
	expect("events.delete", `{"calendar":"u2"}`, 403, `"rule":"line 2"`)

	reload("allow events.* if\n", "policy: kept the rules in force")
	expect("events.delete", `{"calendar":"u1"}`, 200, "line 1")
}

// lockedBuffer collects the verifier's log while the test reads it.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// TestAudit: with -audit, every answer becomes an event on the bus, and the
// last ones go out when the verifier stops.
func TestAudit(t *testing.T) {
	ns, err := natsembed.Start(natsembed.Options{Listen: "127.0.0.1:0", MaxStore: 256 << 20})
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
	ctx := context.Background()
	if err := audit.EnsureStream(ctx, js, audit.StreamOptions{MaxBytes: 64 << 20}); err != nil {
		t.Fatal(err)
	}
	pub, err := revbus.NewPublisher(ctx, nc, revbus.StreamOptions{}) // the verifier follows it
	if err != nil {
		t.Fatal(err)
	}
	defer pub.Close(ctx)
	v := startVerifier(t, "allow events.create if resource.calendar == user\n", "-nats", ns.URL(), "-audit", "-node", "test.host")
	v.ask(t, v.token, "events.create", `{"calendar":"u1"}`)
	v.ask(t, v.token, "events.delete", `{"calendar":"u1"}`)
	v.ask(t, "junk", "events.create", "")
	v.cmd.Process.Signal(syscall.SIGTERM)
	v.cmd.Wait()

	cons, err := js.CreateOrUpdateConsumer(ctx, audit.Stream, jetstream.ConsumerConfig{Durable: "test", AckPolicy: jetstream.AckExplicitPolicy})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := cons.Fetch(10, jetstream.FetchMaxWait(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for msg := range batch.Messages() {
		bt, err := audit.ReadBatch(msg.Data())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(bt.Node, "test_host-") {
			t.Errorf("node %q", bt.Node)
		}
		var e audit.RawEvent
		for {
			ok, err := bt.Next(&e)
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				break
			}
			ev := e.Event()
			got = append(got, fmt.Sprintf("%s %s %s %s %s %s", audit.Kinds[ev.Kind], ev.Outcome, ev.User, ev.Agent, ev.Action, ev.Rule))
		}
	}
	slices.Sort(got)
	want := []string{
		"decide denied u1 scheduler-7 events.delete ",
		"decide ok u1 scheduler-7 events.create line 1",
		"verify malformed    ",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestRateLimit: two verifiers on one bus share an agent's limit. What the
// agent uses at one counts at the other.
func TestRateLimit(t *testing.T) {
	ns, err := natsembed.Start(natsembed.Options{Listen: "127.0.0.1:0", MaxStore: 256 << 20})
	if err != nil {
		t.Fatal(err)
	}
	nc, err := ns.Connect()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pub, err := revbus.NewPublisher(ctx, nc, revbus.StreamOptions{}) // the verifiers follow it
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pub.Close(ctx); nc.Close(); ns.Close() }) // after the verifiers stop
	// Five requests, then one a minute: none comes back within the test.
	const rules = "allow events.create if resource.calendar == user\n"
	a := startVerifier(t, rules, "-nats", ns.URL(), "-rate-agent", "1/m:5")
	b := startVerifier(t, rules, "-nats", ns.URL(), "-rate-agent", "1/m:5")
	var codes []int
	for range 3 {
		code, _ := a.ask(t, a.token, "events.create", `{"calendar":"u1"}`)
		codes = append(codes, code)
	}
	time.Sleep(500 * time.Millisecond) // five reports
	for range 3 {
		code, body := b.ask(t, b.token, "events.create", `{"calendar":"u1"}`)
		codes = append(codes, code)
		if code == http.StatusTooManyRequests && !strings.Contains(body, `"error":"rate_limited"`) {
			t.Errorf("429 body: %s", body)
		}
	}
	time.Sleep(500 * time.Millisecond) // b's report reaches a
	if code, _ := a.ask(t, a.token, "events.delete", ""); code != http.StatusTooManyRequests {
		t.Errorf("over the limit, before the policy: %d", code)
	}
	if fmt.Sprint(codes) != "[200 200 200 200 200 429]" {
		t.Fatalf("got %v: verifier b should allow only the 2 of 5 that a didn't use", codes)
	}
}
