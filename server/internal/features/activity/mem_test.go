package activity

import (
	"runtime"
	"strconv"
	"strings"
	"testing"

	"gitlab.com/nauri/katana-id/server/audit"
)

// TestMemoryWhenFull: a hub with every user holding Keep events must fit
// comfortably on the smallest server (512 MB) beside everything else.
func TestMemoryWhenFull(t *testing.T) {
	if testing.Short() {
		t.Skip("allocates")
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	h := NewHub()
	for i := range MaxUsers {
		user := "0c6f9a52-3b1e-4d4a-9f7e-" + strconv.Itoa(100000000000+i)
		for j := range Keep {
			// Fresh strings, as decoded tokens give: nothing shared.
			h.Add(audit.Event{Kind: audit.KindDecide, Outcome: strings.Clone("ok"), User: strings.Clone(user),
				Agent: "scheduler-" + strconv.Itoa(j%7), Audience: strings.Clone("calendar"), Action: strings.Clone("events.create"),
				Rule: "line " + strconv.Itoa(j%20), Task: "task_" + strconv.Itoa(1e12+j), TokenID: "tok_" + strconv.Itoa(1e15+i*Keep+j)})
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	mb := float64(after.HeapAlloc-before.HeapAlloc) / (1 << 20)
	t.Logf("%d users × %d events: %.0f MB, %.0f bytes an event", MaxUsers, Keep, mb, mb*(1<<20)/float64(MaxUsers*Keep))
	if mb > 64 {
		t.Fatalf("a full hub takes %.0f MB", mb)
	}
	runtime.KeepAlive(h)
}
