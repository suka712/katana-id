package main

import (
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"testing"
	"time"
)

// metric reads one series from the server's /metrics.
func (s *server) metric(series string) float64 {
	s.t.Helper()
	w := httptest.NewRecorder()
	s.metrics.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	m := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(series) + ` (\S+)$`).FindStringSubmatch(w.Body.String())
	if m == nil {
		return 0
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

func TestMetricsCountTheTokenLife(t *testing.T) {
	s := newServer(t)
	cookie := s.signIn()
	_, secret := s.grant(cookie, "scheduler-7")
	tok := s.token(secret, "scheduler-7")
	s.exchange(secret, "scheduler-7", "calendar", "events:delete")
	s.exchange("ktg_nope", "scheduler-7", "calendar", "events:create")
	for range 3 {
		s.verifyCode(tok)
	}
	s.do("POST", "/v1/revoke", url.Values{"token": {tok}}.Encode(), "Content-Type", "application/x-www-form-urlencoded")
	s.verifyCode(tok)

	for series, want := range map[string]float64{
		`katana_token_exchanges_total{result="ok"}`:                                 1,
		`katana_token_exchanges_total{result="invalid_scope"}`:                      1,
		`katana_token_exchanges_total{result="invalid_grant"}`:                      1,
		`katana_verifications_total{result="ok"}`:                                   3,
		`katana_verifications_total{result="revoked"}`:                              1,
		`katana_verify_duration_seconds_count{cached="false"}`:                      1, // the first check
		`katana_verify_duration_seconds_count{cached="true"}`:                       3,
		`katana_revocations_total{kind="token"}`:                                    1,
		`katana_http_requests_total{method="POST",route="/v1/verify",status="401"}`: 1,
		`katana_http_requests_total{method="POST",route="/v1/grants",status="201"}`: 1,
		`katana_revocation_bus_down_seconds`:                                        0,
	} {
		if got := s.metric(series); got != want {
			t.Errorf("%s = %v, want %v", series, got, want)
		}
	}
	// The revocation comes back over the bus too: that is what lag measures.
	for i := 0; s.metric(`katana_revocation_lag_seconds_count`) == 0; i++ {
		if i == 200 {
			t.Fatal("no revocation lag measured")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestLogoutWithoutASession(t *testing.T) {
	s := newServer(t)
	if code, _ := s.do("POST", "/auth/logout", ""); code != 200 {
		t.Fatalf("got %d, want 200", code)
	}
}
