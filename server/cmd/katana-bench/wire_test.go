package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

// Every request must arrive whole, and every answer be counted as what it was,
// also when the server closes the connection after it.
func TestGeneratorCountsWhatTheServerAnswered(t *testing.T) {
	var n, bad atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/v1/verify?x=1" || r.Header.Get("Authorization") == "" || r.Header.Get("Katana-Audience") != "bench" {
			bad.Add(1)
		}
		switch i := n.Add(1); {
		case i%10 == 0:
			http.Error(w, `{"active":false}`, http.StatusUnauthorized)
		case i%10 == 5:
			w.Header().Set("Connection", "close")
			fallthrough
		default:
			w.Write([]byte(`{"active":true}`))
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/v1/verify?x=1")
	g := newGenerator(u, "bench", []string{"Bearer a", "Bearer b"})
	s := g.run(2000, 500*time.Millisecond, 8)
	if bad.Load() != 0 {
		t.Errorf("%d requests arrived wrong", bad.Load())
	}
	if s.sent != 1000 || n.Load() != 1000 || s.ok != 900 || s.statuses["401"] != 100 || s.statuses["error"] != 0 {
		t.Errorf("server saw %d; counted sent %d, ok %d, %v", n.Load(), s.sent, s.ok, s.statuses)
	}
	if c := s.hist.TotalCount(); c != 1000 {
		t.Errorf("%d latencies for 1000 requests", c)
	}
}

func TestGeneratorCountsAServerThatIsGone(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	u, _ := url.Parse(srv.URL)
	srv.Close()
	s := newGenerator(u, "bench", []string{"Bearer a"}).run(100, 100*time.Millisecond, 2)
	if s.sent != 10 || s.ok != 0 || s.statuses["error"] != 10 {
		t.Errorf("sent %d, ok %d, %v", s.sent, s.ok, s.statuses)
	}
}
