package revbus

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

// feedSilence is how long the feed may be silent before the connection counts
// as dead: two beats, and some.
const feedSilence = 2*feedBeat + 2*time.Second

// FeedFollower applies a Feed's revocations to a verifier.
type FeedFollower struct {
	*applier
	url    string
	client *http.Client

	ready     chan struct{}
	readyOnce sync.Once
	caughtUp  atomic.Bool  // on the connection it has now
	heard     atomic.Int64 // when anything last came, in Unix nanoseconds
}

// FollowFeed applies every revocation from the feed at url, such as
// https://api.katanaid.com/v1/revocations, to v: first those that still
// matter, then each new one as it comes, until ctx ends. When the connection
// breaks it connects again and catches up, so none is missed. onApply, if
// not nil, runs right after each revocation takes effect, once for each.
func FollowFeed(ctx context.Context, url string, v *agenttoken.Verifier, onApply func(agenttoken.Revocation)) *FeedFollower {
	f := &FeedFollower{
		applier: newApplier(v, onApply), url: url, ready: make(chan struct{}),
		client: &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			TLSHandshakeTimeout:   3 * time.Second,
			ResponseHeaderTimeout: 5 * time.Second,
			ForceAttemptHTTP2:     true,
		}},
	}
	f.heard.Store(time.Now().UnixNano())
	go f.run(ctx)
	return f
}

// Ready is closed once the follower has applied every revocation that was on
// the feed when it connected. A verifier shouldn't accept tokens before then.
func (f *FeedFollower) Ready() <-chan struct{} { return f.ready }

// Down is how long revocations may have been missed for; 0 while the feed is
// connected and alive.
func (f *FeedFollower) Down() time.Duration {
	silent := time.Since(time.Unix(0, f.heard.Load()))
	if f.caughtUp.Load() && silent < feedSilence {
		return 0
	}
	return silent
}

func (f *FeedFollower) run(ctx context.Context) {
	const first, most = 50 * time.Millisecond, 5 * time.Second
	wait := first
	for {
		err := f.read(ctx)
		if ctx.Err() != nil {
			return
		}
		if f.caughtUp.Swap(false) {
			wait = first // it worked: this is a new problem
		}
		slog.Warn("revbus: the revocation feed broke off; connecting again", "url", f.url, "err", err)
		sleep(ctx, wait/2+rand.N(wait)) // not all verifiers at once
		wait = min(2*wait, most)
	}
}

// read follows one connection until it breaks.
func (f *FeedFollower) read(ctx context.Context) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	res, err := f.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		return fmt.Errorf("the feed answered %s, %s", res.Status, res.Header.Get("Content-Type"))
	}
	silence := time.AfterFunc(feedSilence, func() { cancel(errors.New("nothing heard for " + feedSilence.String())) })
	defer silence.Stop()

	event := ""
	lines := bufio.NewScanner(res.Body)
	for lines.Scan() {
		silence.Reset(feedSilence)
		f.heard.Store(time.Now().UnixNano())
		field, value, _ := strings.Cut(lines.Text(), ":")
		value = strings.TrimPrefix(value, " ")
		switch {
		case field == "event":
			event = value
		case field == "data" && event == "":
			var r agenttoken.Revocation
			if err := json.Unmarshal([]byte(value), &r); err != nil {
				slog.Error("revbus: skipping a malformed revocation", "err", err)
				continue
			}
			f.apply(r)
		case field == "data" && event == "ready":
			f.caughtUp.Store(true)
			f.readyOnce.Do(func() { close(f.ready) })
		case lines.Text() == "": // the end of an event
			event = ""
		}
	}
	if err := context.Cause(ctx); err != nil {
		return err
	}
	if err := lines.Err(); err != nil {
		return err
	}
	return errors.New("the server ended it")
}
