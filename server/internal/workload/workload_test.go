package workload

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gitlab.com/nauri/katana-id/server/agenttoken"
	"gitlab.com/nauri/katana-id/server/internal/workload/workloadtest"
)

const katana = "https://katana.test"

func TestCheck(t *testing.T) {
	acme, evil := workloadtest.New(t, "acme.com"), workloadtest.New(t, "evil.com")
	v, err := New(t.Context(), katana, acme.Spec(), acme.Trust())
	if err != nil {
		t.Fatal(err)
	}
	const scheduler = "spiffe://acme.com/scheduler"
	good := acme.SVID(scheduler, time.Minute, katana)
	waitFor(t, func() bool { _, err := v.Check(t.Context(), good); return err == nil })

	if id, err := v.Check(t.Context(), good); id != scheduler || err != nil {
		t.Fatalf("got %q, %v", id, err)
	}
	head, sig, _ := strings.Cut(good, ".")
	for name, token := range map[string]string{
		"for another service":           acme.SVID(scheduler, time.Minute, "https://calendar.test"),
		"for nobody":                    acme.SVID(scheduler, time.Minute),
		"expired":                       acme.SVID(scheduler, -2*time.Minute, katana),
		"another domain's own":          evil.SVID("spiffe://evil.com/scheduler", time.Minute, katana),
		"another domain, posing as one": evil.SVID(scheduler, time.Minute, katana),
		"not a SPIFFE ID":               acme.SVID("scheduler-7", time.Minute, katana),
		"unsigned":                      "eyJhbGciOiJub25lIn0." + sig,
		"cut off":                       head + ".",
		"not a JWT":                     "scheduler-7",
		"empty":                         "",
	} {
		if id, err := v.Check(t.Context(), token); err == nil || id != "" || errors.Is(err, agenttoken.ErrWorkloadUnknowable) {
			t.Errorf("%s: got %q, %v", name, id, err)
		}
	}
}

// While a trust domain's keys can't be had, nobody can tell a good SVID from a
// bad one: that is not the agent's fault, and it must not let anyone in.
func TestCheckWithoutABundle(t *testing.T) {
	acme := workloadtest.New(t, "acme.com")
	acme.Down(true)
	v, err := New(t.Context(), katana, acme.Spec(), acme.Trust())
	if err != nil {
		t.Fatal(err)
	}
	id, err := v.Check(t.Context(), acme.SVID("spiffe://acme.com/scheduler", time.Minute, katana))
	if id != "" || !errors.Is(err, agenttoken.ErrWorkloadUnknowable) {
		t.Fatalf("got %q, %v", id, err)
	}
	var none *Verifier
	if id, err := none.Check(t.Context(), "x"); id != "" || !errors.Is(err, agenttoken.ErrWorkloadUnknowable) {
		t.Fatalf("without any trust domain: %q, %v", id, err)
	}
}

func TestAccepts(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel() // nothing here needs a bundle
	v, err := New(ctx, katana, "acme.com=https://spire.acme.com:8443, b.test=https://b.test/bundle")
	if err != nil {
		t.Fatal(err)
	}
	for id, ok := range map[string]bool{
		"spiffe://acme.com/scheduler":         true,
		"spiffe://b.test/ns/agents/sa/mail":   true,
		"spiffe://acme.com":                   false, // the domain, not a workload in it
		"spiffe://evil.com/scheduler":         false,
		"https://acme.com/scheduler":          false,
		"spiffe://acme.com/../scheduler":      false,
		"spiffe://acme.com/scheduler?x=1":     false,
		"spiffe://ACME.com/scheduler":         false,
		"":                                    false,
		"spiffe://acme.com/" + long(maxIDLen): false,
	} {
		if err := v.Accepts(id); (err == nil) != ok {
			t.Errorf("%.60q: %v", id, err)
		}
	}
	var none *Verifier
	if none.Accepts("spiffe://acme.com/scheduler") == nil {
		t.Error("accepted without any trust domain")
	}
}

func TestSpec(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, spec := range []string{"", "acme.com", "acme.com=", "acme.com=http://spire.acme.com", "Acme!=https://x", "acme.com=https://a,acme.com=https://b", "acme.com=https://a,"} {
		if _, err := New(ctx, katana, spec); err == nil {
			t.Errorf("%q was accepted", spec)
		}
	}
}

func TestNextRefresh(t *testing.T) {
	w := &watcher{}
	for hint, want := range map[time.Duration]time.Duration{0: 5 * time.Minute, time.Second: 10 * time.Second, time.Minute: time.Minute, 28 * 24 * time.Hour: time.Hour} {
		if got := w.NextRefresh(hint); got != want {
			t.Errorf("hint %s: %s, want %s", hint, got, want)
		}
	}
	w.failed = true
	if got := w.NextRefresh(time.Hour); got != 10*time.Second {
		t.Errorf("after a failure: %s", got)
	}
	if got := w.NextRefresh(time.Hour); got != time.Hour {
		t.Errorf("after it works again: %s", got)
	}
}

func long(n int) string { return strings.Repeat("x", n) }

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("still not after 5 s")
		}
	}
}
