package activity

import (
	"sync"
	"time"

	"github.com/nats-io/nats.go"

	"gitlab.com/nauri/katana-id/server/audit"
)

// Follow adds every audit event published on nc to h: those of
// katana-verifiers that share this bus. It reads the subjects directly, not
// the stream, so it takes nothing from the audit log's consumer and sees
// events only while it runs. A batch an emitter had to publish again is
// shown once. Stop it with the returned subscription's Unsubscribe.
func Follow(nc *nats.Conn, h *Hub) (*nats.Subscription, error) {
	seen := &recentIDs{ids: map[string]time.Time{}}
	sub, err := nc.Subscribe(audit.Subjects, func(m *nats.Msg) {
		if id := m.Header.Get(nats.MsgIdHdr); id != "" && !seen.first(id) {
			return
		}
		b, err := audit.ReadBatch(m.Data)
		if err != nil {
			return
		}
		var e audit.RawEvent
		for {
			ok, err := b.Next(&e)
			if err != nil || !ok {
				return
			}
			h.Add(e.Event())
		}
	})
	if err != nil {
		return nil, err
	}
	sub.SetPendingLimits(-1, 64<<20)
	return sub, nil
}

// recentIDs remembers message ids for as long as the audit stream dedupes
// them.
type recentIDs struct {
	mu    sync.Mutex
	ids   map[string]time.Time
	prune time.Time
}

func (r *recentIDs) first(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if now.Sub(r.prune) > audit.Dedupe {
		for k, t := range r.ids {
			if now.Sub(t) > audit.Dedupe {
				delete(r.ids, k)
			}
		}
		r.prune = now
	}
	if _, ok := r.ids[id]; ok {
		return false
	}
	r.ids[id] = now
	return true
}
