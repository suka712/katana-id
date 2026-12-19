package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitlab.com/nauri/katana-id/server/benchfmt"
)

const sample = `goos: darwin
BenchmarkVerifyCached-8   	90173018	        27.28 ns/op	  36660256 checks/s	       0 B/op	       0 allocs/op
BenchmarkVerifyCold-8     	  273961	      8783 ns/op	    113859 checks/s	    1677 B/op	      27 allocs/op
BenchmarkVerifyCached-8   	90173018	        29.00 ns/op	  36660256 checks/s	       0 B/op	       0 allocs/op
BenchmarkVerifyCached-8   	90173018	        26.00 ns/op	  36660256 checks/s	       0 B/op	       0 allocs/op
PASS
`

func TestParseBench(t *testing.T) {
	got := parseBench(strings.NewReader(sample))
	if len(got) != 2 || got[0].Name != "VerifyCached" || got[1].Name != "VerifyCold" {
		t.Fatalf("%+v", got)
	}
	c := got[0]
	if c.Runs != 3 || c.Procs != 8 || c.MedianNsPerOp != 27.28 || c.AllocsPerOp != 0 {
		t.Fatalf("%+v", c)
	}
	if got[1].AllocsPerOp != 27 {
		t.Fatalf("allocs %v", got[1].AllocsPerOp)
	}
}

func TestCompare(t *testing.T) {
	dir := t.TempDir()
	write := func(name, ns string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte("BenchmarkVerifyCached-8 100 "+ns+" ns/op\n"), 0o644)
		return p
	}
	base := write("old.txt", "100")
	if err := compareCmd([]string{base, write("same.txt", "109")}); err != nil {
		t.Fatalf("9%% slower failed: %v", err)
	}
	if err := compareCmd([]string{base, write("slow.txt", "111")}); err != exitCode(3) {
		t.Fatalf("11%% slower: got %v, want exit 3", err)
	}
	if err := compareCmd([]string{filepath.Join(dir, "missing.txt"), write("new.txt", "500")}); err != nil {
		t.Fatalf("no baseline should pass: %v", err)
	}
}

func TestAckTable(t *testing.T) {
	a := newAckTable(2, 2)
	for _, line := range []string{"0 0 100 1", "0 0 999 1", "1 0 200 0", "x", "5 0 1 1", "0 9 1 1", "0 1 300 1"} {
		a.add(line)
	}
	if a.at[0][0].at != 100 || !a.at[0][0].refused {
		t.Fatalf("first ack overwritten or lost: %+v", a.at[0][0])
	}
	if a.at[0][1].refused || a.at[1][0].at != 300 || a.left != 1 {
		t.Fatalf("table %+v, left %d", a.at, a.left)
	}
	a.add("1 1 400 1")
	select {
	case <-a.done:
	default:
		t.Fatal("not done with every ack in")
	}
}

func TestCostLine(t *testing.T) {
	m := benchfmt.Machine{Instance: "c7g.2xlarge", PricePerHour: 0.36}
	for _, tc := range []struct {
		rate float64
		unit string
		want string
	}{
		{100_000, "checks/s", "; **$1.00 per billion checks** at $0.3600 an hour"},
		{5_000_000, "checks/s", "; **$0.0200 per billion checks** at $0.3600 an hour"},
		{20_000, "tokens", "; **$5.00 per billion tokens** at $0.3600 an hour"},
		{2_000, "tokens/s", "; **$50.0 per billion tokens** at $0.3600 an hour"},
		{1e9, "checks/s", "; **$0.000100 per billion checks** at $0.3600 an hour"},
	} {
		if got := cost(m, tc.rate, tc.unit); got != tc.want {
			t.Errorf("%v %s: %q, want %q", tc.rate, tc.unit, got, tc.want)
		}
	}
	if got := cost(benchfmt.Machine{}, 100_000, "checks/s"); got != "" {
		t.Errorf("no price: %q", got)
	}
}
