package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

// TestPolicy runs the real binary: a good token is allowed or denied by the
// -policy file, and SIGHUP puts new rules in force unless they don't compile.
func TestPolicy(t *testing.T) {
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
	write := func(path, s string) {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(jwks, string(agenttoken.MarshalJWKS(key)))
	write(rules, "allow events.create if resource.calendar == user\n")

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
	var logs lockedBuffer
	cmd := exec.Command(bin, "-addr", addr, "-issuer", iss.Name, "-jwks", jwks, "-audience", "calendar", "-policy", rules)
	cmd.Stdout, cmd.Stderr = &logs, &logs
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
		if i == 100 {
			t.Fatal("verifier never came up")
		}
		time.Sleep(50 * time.Millisecond)
	}

	ask := func(action, resource string) (int, string) {
		req, _ := http.NewRequest("POST", "http://"+addr+"/v1/verify", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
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
