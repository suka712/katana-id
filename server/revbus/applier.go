package revbus

import (
	"log/slog"
	"sync/atomic"
	"time"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

// applier applies revocations to a verifier, each once however often it
// comes. Only one goroutine may call apply.
type applier struct {
	v       *agenttoken.Verifier
	onApply func(agenttoken.Revocation)
	applied atomic.Uint64
	seen    map[string]time.Time // ids applied, and when
	pruned  time.Time
}

func newApplier(v *agenttoken.Verifier, onApply func(agenttoken.Revocation)) *applier {
	return &applier{v: v, onApply: onApply, seen: map[string]time.Time{}}
}

// Applied counts the revocations applied so far.
func (a *applier) Applied() uint64 { return a.applied.Load() }

func (a *applier) apply(r agenttoken.Revocation) {
	if _, ok := a.seen[r.ID]; ok {
		return
	}
	if err := a.v.Apply(r); err != nil {
		slog.Error("revbus: skipping a revocation", "id", r.ID, "err", err)
		return
	}
	now := time.Now()
	a.seen[r.ID] = now
	a.applied.Add(1)
	if a.onApply != nil {
		a.onApply(r)
	}
	if now.Sub(a.pruned) > time.Minute {
		a.pruned = now
		for id, at := range a.seen {
			if now.Sub(at) > 2*Retention {
				delete(a.seen, id)
			}
		}
	}
}
