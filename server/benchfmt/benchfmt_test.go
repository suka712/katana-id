package benchfmt

import (
	"math"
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

func TestCostPerBillion(t *testing.T) {
	for _, tc := range []struct{ price, rate, want float64 }{
		{0.36, 100_000, 1},      // 1e9 checks take 10,000 s: 2.78 h at $0.36
		{0.36, 5_000_000, 0.02}, // 200 s
		{0, 100_000, 0},         // no price, no cost
		{0.36, 0, 0},
	} {
		if got := CostPerBillion(tc.price, tc.rate); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("$%v/h at %v/s: %v, want %v", tc.price, tc.rate, got, tc.want)
		}
	}
}

// TestHeadlineNeedsTheReferenceMachine: a run can be labelled headline only
// where the machine says what it is.
func TestHeadlineNeedsTheReferenceMachine(t *testing.T) {
	t.Setenv(EnvInstance, "")
	if _, err := New("micro", "headline"); err == nil {
		t.Error("a headline run with no instance was accepted")
	}
	if _, err := New("micro", "fast"); err == nil {
		t.Error("an unknown label was accepted")
	}
	if _, err := New("micro", "dev-only"); err != nil {
		t.Error(err)
	}
	t.Setenv(EnvInstance, "c7g.2xlarge")
	t.Setenv(EnvRegion, "ap-southeast-1")
	t.Setenv(EnvPrice, "0.3264")
	r, err := New("micro", "headline")
	if err != nil {
		t.Fatal(err)
	}
	if m := r.Machine; m.Instance != "c7g.2xlarge" || m.Region != "ap-southeast-1" || m.PricePerHour != 0.3264 {
		t.Errorf("machine %+v", m)
	}
}
