package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
