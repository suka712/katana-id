package benchfmt

import (
	"fmt"
	"strings"
	"testing"
)

func TestSaveNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	r := &Result{Kind: "revocation", Commit: "abc"}
	var paths []string
	for range 3 {
		p, err := r.Save(dir)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if paths[0] == paths[1] || paths[1] == paths[2] || !strings.HasSuffix(paths[2], "-3.json") {
		t.Fatalf("paths %v", paths)
	}
}

// Two threads to a core, listed the way Linux lists them: every core's first
// thread, then every core's second.
func TestCPUInfoCountsTheWholeMachine(t *testing.T) {
	var info strings.Builder
	for i := range 8 {
		fmt.Fprintf(&info, "processor\t: %d\nmodel name\t: Some CPU @ 3.10GHz\nphysical id\t: 0\ncore id\t\t: %d\n\n", i, i%4)
	}
	m := Machine{Cores: 4} // what a process pinned to four threads counts
	m.readCPUInfo(info.String())
	if m.CPU != "Some CPU @ 3.10GHz" || m.Cores != 4 || m.Threads != 8 {
		t.Errorf("got %+v, want 4 cores and 8 threads", m)
	}

	arm := Machine{Cores: 4}
	arm.readCPUInfo("processor\t: 0\nBogoMIPS\t: 50.00\n\nprocessor\t: 1\n")
	if arm.Cores != 4 || arm.Threads != 0 {
		t.Errorf("without core ids got %+v, want it left alone", arm)
	}
}
