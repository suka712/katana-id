package apikeys

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.com/nauri/katana-id/server/internal/db"
	gendb "gitlab.com/nauri/katana-id/server/internal/db/generated"
	"gitlab.com/nauri/katana-id/server/internal/features/normalize"
	"gitlab.com/nauri/katana-id/server/internal/features/normalize/datetime"
	"gitlab.com/nauri/katana-id/server/internal/limits"
)

type app struct {
	t    *testing.T
	http http.Handler
	pool *pgxpool.Pool
}

// newApp needs a disposable Postgres in TEST_DB_URL. CI always sets it.
func newApp(t *testing.T) *app {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	_, pool, err := db.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.RunMigrations(url); err != nil {
		t.Fatal(err)
	}
	// The test signs in by header; session cookies are the auth package's job.
	session := func(r *http.Request) (string, bool) {
		email := r.Header.Get("X-Test-Email")
		return email, email != ""
	}
	h := NewHandler(pool, session, limits.New(nil))
	r := chi.NewRouter()
	r.Route("/v1", func(r chi.Router) {
		r.Route("/api-keys", h.Routes)
		normalize.NewHandler(normalize.Config{
			Normalizers:  []normalize.Normalizer{datetime.New()},
			SessionEmail: session,
			LookupKey:    h.Lookup,
		}).Routes(r)
	})
	return &app{t, r, pool}
}

func (a *app) user() string {
	a.t.Helper()
	email := uuid.NewString() + "@example.com"
	if _, err := gendb.New(a.pool).CreateUser(context.Background(), gendb.CreateUserParams{Username: "test", Email: email}); err != nil {
		a.t.Fatal(err)
	}
	return email
}

func (a *app) do(method, path, body string, headers ...string) (int, map[string]any, http.Header) {
	a.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	a.http.ServeHTTP(w, r)
	var out map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			a.t.Fatalf("%s %s: %v in %q", method, path, err, w.Body)
		}
	}
	return w.Code, out, w.Header()
}

func (a *app) create(email, name string) (id, key string) {
	a.t.Helper()
	code, body, _ := a.do("POST", "/v1/api-keys", fmt.Sprintf(`{"name":%q}`, name), "X-Test-Email", email)
	if code != 201 {
		a.t.Fatalf("create: %d %v", code, body)
	}
	return body["id"].(string), body["key"].(string)
}

const mai = `{"input":"ngày mai"}`

func TestKeyLifecycle(t *testing.T) {
	a := newApp(t)
	email := a.user()
	id, key := a.create(email, " Máy chủ ")
	if !strings.HasPrefix(key, "ktn_") || len(key) != 30 {
		t.Errorf("key %q", key)
	}

	// Only the hash and a short prefix are stored.
	var row string
	var hashed []byte
	if err := a.pool.QueryRow(context.Background(), "SELECT k::text, key_hash FROM api_keys k WHERE id = $1", id).Scan(&row, &hashed); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row, key[shownChars:]) || !bytes.Equal(hashed, hash(key)) {
		t.Errorf("stored row %s", row)
	}

	if code, body, _ := a.do("POST", "/v1/normalize/datetime", mai, "Authorization", "Bearer "+key); code != 200 || body["status"] != "ok" {
		t.Fatalf("normalize: %d %v", code, body)
	}

	code, body, header := a.do("GET", "/v1/api-keys", "", "X-Test-Email", email)
	listed := body["keys"].([]any)
	if code != 200 || len(listed) != 1 || header.Get("Cache-Control") != "no-store" {
		t.Fatalf("list: %d %v", code, body)
	}
	k := listed[0].(map[string]any)
	if _, leaked := k["key"]; leaked || k["name"] != "Máy chủ" || k["prefix"] != key[:shownChars] || k["last_used_at"] == nil || k["daily_limit"] != 1000.0 {
		t.Errorf("listed key %v", k)
	}

	if code, _, _ := a.do("DELETE", "/v1/api-keys/"+id, "", "X-Test-Email", email); code != 204 {
		t.Fatalf("revoke: %d", code)
	}
	code, body, header = a.do("POST", "/v1/normalize/datetime", mai, "Authorization", "Bearer "+key)
	if code != 401 || body["code"] != "unauthorized" || header.Get("WWW-Authenticate") == "" {
		t.Errorf("revoked key: %d %v", code, body)
	}
	if code, _, _ := a.do("DELETE", "/v1/api-keys/"+id, "", "X-Test-Email", email); code != 404 {
		t.Errorf("second revoke: %d", code)
	}
	if _, body, _ := a.do("GET", "/v1/api-keys", "", "X-Test-Email", email); len(body["keys"].([]any)) != 0 {
		t.Errorf("revoked key still listed: %v", body)
	}
}

func TestKeysArePrivate(t *testing.T) {
	a := newApp(t)
	owner, other := a.user(), a.user()
	id, key := a.create(owner, "mine")
	if _, body, _ := a.do("GET", "/v1/api-keys", "", "X-Test-Email", other); len(body["keys"].([]any)) != 0 {
		t.Errorf("other user sees %v", body)
	}
	if code, _, _ := a.do("DELETE", "/v1/api-keys/"+id, "", "X-Test-Email", other); code != 404 {
		t.Errorf("other user's revoke: %d", code)
	}
	if code, _, _ := a.do("POST", "/v1/normalize/datetime", mai, "Authorization", "Bearer "+key); code != 200 {
		t.Errorf("key stopped working: %d", code)
	}
	// Neither strangers nor a key itself can manage keys.
	for _, h := range [][]string{nil, {"Authorization", "Bearer " + key}} {
		for _, c := range [][2]string{{"GET", "/v1/api-keys"}, {"POST", "/v1/api-keys"}, {"DELETE", "/v1/api-keys/" + id}} {
			if code, _, _ := a.do(c[0], c[1], `{"name":"x"}`, h...); code != 401 {
				t.Errorf("%s with %v: %d", c[0], h, code)
			}
		}
	}
}

func TestDailyLimitPerKey(t *testing.T) {
	a := newApp(t)
	email := a.user()
	id, small := a.create(email, "small")
	_, normal := a.create(email, "normal")
	if _, err := a.pool.Exec(context.Background(), "UPDATE api_keys SET daily_limit = 2 WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{200, 200, 429} {
		code, body, header := a.do("POST", "/v1/normalize/datetime", mai, "Authorization", "Bearer "+small)
		if code != want || header.Get("X-RateLimit-Limit") != "2" {
			t.Errorf("call %d: %d %v", i+1, code, body)
		}
	}
	if code, _, _ := a.do("POST", "/v1/normalize/datetime", mai, "Authorization", "Bearer "+normal); code != 200 {
		t.Errorf("the other key: %d", code)
	}
	batch := `{"items":[{"input":"mai"},{"input":"mai"},{"input":"mai"}]}`
	if code, _, _ := a.do("POST", "/v1/normalize/datetime/batch", batch, "Authorization", "Bearer "+normal); code != 200 {
		t.Errorf("batch: %d", code)
	}
}

func TestAccountLimitSpansKeys(t *testing.T) {
	a := newApp(t)
	email := a.user()
	id, first := a.create(email, "first")
	batch := `{"items":[` + strings.Repeat(`{"input":"mai"},`, 99) + `{"input":"mai"}]}`
	send := func(key string, want int, left string) {
		t.Helper()
		code, body, header := a.do("POST", "/v1/normalize/datetime/batch", batch, "Authorization", "Bearer "+key)
		if code != want || header.Get("X-RateLimit-Remaining") != left {
			t.Fatalf("got %d with %s left, want %d with %s: %v", code, header.Get("X-RateLimit-Remaining"), want, left, body["code"])
		}
	}
	for i := range 6 {
		send(first, 200, fmt.Sprint(900-100*i))
	}
	// Replacing the key doesn't give the account a fresh allowance.
	if code, _, _ := a.do("DELETE", "/v1/api-keys/"+id, "", "X-Test-Email", email); code != 204 {
		t.Fatalf("revoke: %d", code)
	}
	_, second := a.create(email, "second")
	for i := range 4 {
		send(second, 200, fmt.Sprint(300-100*i))
	}
	send(second, 429, "0")
	_, third := a.create(email, "third")
	send(third, 429, "0")

	_, other := a.create(a.user(), "someone else")
	send(other, 200, "900")
}

func TestBadKeys(t *testing.T) {
	a := newApp(t)
	email := a.user()
	for _, auth := range []string{"Bearer", "Bearer ktn_nope", "Bearer sk_123", "Basic abc", "ktn_nope"} {
		// A wrong key is refused even when the caller is also signed in.
		if code, body, _ := a.do("POST", "/v1/normalize/datetime", mai, "Authorization", auth, "X-Test-Email", email); code != 401 {
			t.Errorf("%q: %d %v", auth, code, body)
		}
	}
	// A database failure is not the caller's fault.
	_, key := a.create(email, "x")
	a.pool.Close()
	if code, body, _ := a.do("POST", "/v1/normalize/datetime", mai, "Authorization", "Bearer "+key); code != 500 || body["code"] != "internal" {
		t.Errorf("database down: %d %v", code, body)
	}
}

func TestCreateRules(t *testing.T) {
	a := newApp(t)
	email := a.user()
	for _, body := range []string{``, `{}`, `{"name":"  "}`, `{"name":"a\nb"}`, `{"name":"` + strings.Repeat("ạ", 51) + `"}`, `{"name":"a"}{}`, `[]`} {
		if code, out, _ := a.do("POST", "/v1/api-keys", body, "X-Test-Email", email); code != 400 || out["code"] != "invalid_request" {
			t.Errorf("%s: %d %v", body, code, out)
		}
	}
	// The cap holds when requests race.
	var wg sync.WaitGroup
	codes := make([]int, 9)
	for i := range codes {
		wg.Go(func() { codes[i], _, _ = a.do("POST", "/v1/api-keys", `{"name":"race"}`, "X-Test-Email", email) })
	}
	wg.Wait()
	n := map[int]int{}
	for _, c := range codes {
		n[c]++
	}
	if n[201] != maxActive || n[409] != len(codes)-maxActive {
		t.Errorf("codes %v", n)
	}
	// The tenth attempt today is allowed, the eleventh isn't.
	a.do("POST", "/v1/api-keys", `{"name":"x"}`, "X-Test-Email", email)
	if code, body, _ := a.do("POST", "/v1/api-keys", `{"name":"x"}`, "X-Test-Email", email); code != 429 || body["code"] != "rate_limited" {
		t.Errorf("11th create: %d %v", code, body)
	}
}
