package agenttoken

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// RemoteKeys fetches an issuer's JWKS and keeps it fresh. A key id it hasn't
// seen makes it fetch again, at most once per MinInterval, so a flood of
// tokens with made-up key ids can't flood the issuer.
type RemoteKeys struct {
	URL         string
	Client      *http.Client
	MinInterval time.Duration

	mu      sync.RWMutex
	keys    KeySet
	fetchMu sync.Mutex
	last    time.Time
}

// NewRemoteKeys fetches the key set once before returning.
func NewRemoteKeys(ctx context.Context, url string) (*RemoteKeys, error) {
	k := &RemoteKeys{URL: url, Client: &http.Client{Timeout: 5 * time.Second}, MinInterval: 30 * time.Second}
	if err := k.Refresh(ctx); err != nil {
		return nil, err
	}
	return k, nil
}

func (k *RemoteKeys) PublicKey(kid string) (ed25519.PublicKey, bool) {
	k.mu.RLock()
	pub, ok := k.keys[kid]
	k.mu.RUnlock()
	if ok {
		return pub, true
	}
	if k.fetchMu.TryLock() { // someone else fetching: don't queue behind them
		stale := time.Since(k.last) >= k.MinInterval
		k.fetchMu.Unlock()
		if stale {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if k.Refresh(ctx) == nil {
				k.mu.RLock()
				pub, ok = k.keys[kid]
				k.mu.RUnlock()
			}
		}
	}
	return pub, ok
}

// Refresh fetches the key set now.
func (k *RemoteKeys) Refresh(ctx context.Context) error {
	k.fetchMu.Lock()
	defer k.fetchMu.Unlock()
	k.last = time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.URL, nil)
	if err != nil {
		return err
	}
	res, err := k.Client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("agenttoken: JWKS fetch: %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	set, err := ParseJWKS(data)
	if err != nil {
		return err
	}
	k.mu.Lock()
	k.keys = set
	k.mu.Unlock()
	return nil
}

// RefreshEvery refreshes on a timer until stop is closed.
func (k *RemoteKeys) RefreshEvery(every time.Duration, stop <-chan struct{}, onErr func(error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := k.Refresh(ctx); err != nil && onErr != nil {
				onErr(err)
			}
			cancel()
		}
	}
}
