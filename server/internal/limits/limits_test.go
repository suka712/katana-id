package limits

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// client needs a disposable Redis in TEST_REDIS_URL. CI always sets it.
func client(t *testing.T) *redis.Client {
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("TEST_REDIS_URL is not set")
	}
	o, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(o)
	t.Cleanup(func() { rdb.Close() })
	return rdb
}

func TestWindowSlides(t *testing.T) {
	l := New(nil)
	now := time.Unix(1_800_000_000, 0) // the start of a minute
	l.now = func() time.Time { return now }
	ten := Limit{"ten", 10, time.Minute}
	take := func(n int, wantOK bool, wantLeft int) {
		t.Helper()
		if r := l.Take(context.Background(), n, ten.For("a")); r.OK != wantOK || r.Remaining != wantLeft {
			t.Fatalf("at %s: %+v, want %v with %d left", now.Format("04:05"), r, wantOK, wantLeft)
		}
	}
	take(10, true, 0)
	take(1, false, 0)
	now = now.Add(90 * time.Second) // half of the first minute still counts
	take(6, false, 5)
	take(5, true, 0)
	now = now.Add(3 * time.Minute)
	take(1, true, 9)
	if r := l.Take(context.Background(), 10, ten.For("b")); !r.OK {
		t.Fatal("another caller shares the count")
	}
}

// A refusal by one limit must not use up another.
func TestAllOrNothing(t *testing.T) {
	l := New(nil)
	small, big := Limit{"small", 2, time.Hour}, Limit{"big", 10, time.Hour}
	for i, want := range []bool{true, true, false, false} {
		r := l.Take(context.Background(), 1, big.For("a"), small.For("a"))
		if r.OK != want || r.Limit.Name != "small" {
			t.Fatalf("take %d: %+v", i+1, r)
		}
	}
	if r := l.Take(context.Background(), 1, big.For("a")); r.Remaining != 7 {
		t.Fatalf("the refused ones were counted: %+v", r)
	}
}

// Memory and the Redis script must agree on every step of a random run, over
// many window borders.
func TestSameAnswers(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	mem, shared := New(nil), New(client(t))
	mem.now = func() time.Time { return now }
	shared.now = mem.now
	run := uuid.NewString()
	limits := []Limit{{"s" + run, 5, time.Second}, {"m" + run, 40, time.Minute}, {"d" + run, 300, 24 * time.Hour}}
	refused := 0
	for i := range 5000 {
		now = now.Add(time.Duration(rand.IntN(700)) * time.Millisecond)
		if rand.IntN(100) == 0 {
			now = now.Add(time.Duration(rand.IntN(36)) * time.Hour)
		}
		var counts []Count
		for _, l := range limits {
			if rand.IntN(3) > 0 {
				counts = append(counts, l.For(fmt.Sprint(rand.IntN(3))))
			}
		}
		if len(counts) == 0 {
			continue
		}
		n := 1 + rand.IntN(3)
		a, b := mem.Take(context.Background(), n, counts...), shared.Take(context.Background(), n, counts...)
		if a.OK != b.OK || a.Remaining != b.Remaining || a.Limit != b.Limit || !a.Reset.Equal(b.Reset) {
			t.Fatalf("step %d, %d against %v:\nmemory %+v\nRedis  %+v", i, n, counts, a, b)
		}
		if !a.OK {
			refused++
		}
	}
	if refused < 100 || shared.Alone() > 0 {
		t.Fatalf("%d refusals, %d without Redis: the run proves little", refused, shared.Alone())
	}
}

// Replicas racing for the last places never let one too many through.
func TestReplicasShareCounts(t *testing.T) {
	limit := Limit{"race-" + uuid.NewString(), 100, time.Hour}
	var ok atomic.Int64
	var wg sync.WaitGroup
	for range 4 {
		replica := New(client(t))
		for range 8 {
			wg.Go(func() {
				for range 20 {
					if replica.Take(context.Background(), 1, limit.For("a")).OK {
						ok.Add(1)
					}
				}
			})
		}
	}
	wg.Wait()
	if ok.Load() != 100 {
		t.Fatalf("%d of 640 got through, want 100", ok.Load())
	}
}

func TestCountsAloneWithoutRedis(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1}) // nothing listens there
	defer rdb.Close()
	l := New(rdb)
	var refused []string
	l.Refused = func(name string) { refused = append(refused, name) }
	h := l.Middleware(Limit{"two", 2, time.Minute}, func(*http.Request) string { return "a" })(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	start := time.Now()
	for i, want := range []int{200, 200, 429} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if w.Code != want || w.Header().Get("X-RateLimit-Limit") != "2" || (w.Header().Get("Retry-After") == "60") != (want == 429) {
			t.Fatalf("request %d: %d %v", i+1, w.Code, w.Header())
		}
	}
	if l.Alone() != 3 || len(refused) != 1 || refused[0] != "two" {
		t.Fatalf("alone %d, refused %v", l.Alone(), refused)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %s: Redis being down holds requests up", d)
	}
}
