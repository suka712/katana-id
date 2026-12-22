package agenttoken

import (
	"bytes"
	"testing"
	"time"
)

func TestSharedKeyring(t *testing.T) {
	secret := bytes.Repeat([]byte{7}, 32)
	const day, keep = 24 * time.Hour, 15 * time.Minute
	midnight := time.Unix(20_000*86400, 0)
	now := midnight.Add(-time.Hour)
	at := func(skew time.Duration) *Keyring {
		r, err := newSharedKeyring(secret, day, keep, func() time.Time { return now.Add(skew) })
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// Three processes, two with clocks a little off.
	rings := []*Keyring{at(0), at(2 * time.Second), at(-2 * time.Second)}
	everyoneAccepts := func(when string) {
		t.Helper()
		for i, signer := range rings {
			iss := &Issuer{Name: "https://katana.test", Keys: signer, Now: func() time.Time { return now }}
			tok, _, err := iss.Issue(Request{UserID: "u", AgentID: "a", Audience: "t", Scopes: []string{"s"}, TaskID: "x"})
			if err != nil {
				t.Fatal(err)
			}
			for j, keys := range rings {
				if _, err := NewVerifier(Config{Issuer: "https://katana.test", Keys: keys, Now: func() time.Time { return now }}).Verify(tok, "t"); err != nil {
					t.Fatalf("%s: %d refuses a token of %d: %v", when, j, i, err)
				}
			}
		}
	}
	everyoneAccepts("before midnight")
	old, next := rings[0].Active(), rings[0].next
	if at(0).Active().ID != old.ID {
		t.Fatal("a restart changed the key")
	}
	for _, d := range []time.Duration{-time.Second, 0, time.Second, 3 * time.Second} {
		now = midnight.Add(d)
		everyoneAccepts("midnight " + d.String())
	}
	if rings[0].Active().ID != next.ID {
		t.Fatal("the key published as next is not the one that came next")
	}
	if !bytes.Contains(rings[0].JWKS(), []byte(old.ID)) {
		t.Fatal("the last key is gone from the JWKS while its tokens live")
	}
	now = midnight.Add(keep)
	if _, ok := rings[0].PublicKey(old.ID); ok {
		t.Fatal("the last key is still good after its tokens are gone")
	}
	if rings[0].Rotate() == nil {
		t.Fatal("Rotate moved one ring away from the others")
	}

	other, err := NewSharedKeyring(bytes.Repeat([]byte{8}, 32), day, keep)
	if err != nil || other.Active().ID == at(0).Active().ID {
		t.Fatalf("another secret gives the same key (%v)", err)
	}
	if _, err := NewSharedKeyring([]byte("short"), day, keep); err == nil {
		t.Fatal("took a five-byte secret")
	}
}
