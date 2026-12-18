package benchfmt

import (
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
