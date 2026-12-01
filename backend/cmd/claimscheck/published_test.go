package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Rulings promoted into the pool after the figures were published are left
// out of the counts and hashes the document records.
func TestPromotedRulingsAreLeftOutOfPublishedFigures(t *testing.T) {
	root := t.TempDir()
	put := func(rel, s string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := `{"ruling":"N1","date":"2026-09-01"}` + "\n"
	pool := old + `{"ruling":"N2","date":"2026-11-02"}` + "\n"
	put(labelsFile, pool)
	put("backend/data/labels.jsonl", pool)
	put(usmcaFile, old)
	put("backend/data/facts/N1.txt", "a\n")
	put("backend/data/facts/N2.txt", "b\n")
	put(promotedFile, `{"promotions":[{"name":"2026-12","rulings":["N2"],"usmca":[]}]}`)

	names, err := factNames(root)
	if err != nil || len(names) != 1 || names[0] != "N1.txt" {
		t.Fatalf("fact names = %v, %v", names, err)
	}
	h, err := entryHash(root, "backend/data/labels.jsonl")
	if err != nil || h != bytesSum([]byte(old)) {
		t.Fatalf("hash = %s, %v; want the hash of the published file", h, err)
	}

	put(sumsFile, bytesSum([]byte("x"))+"  data/flips.jsonl\n"+bytesSum([]byte("m"))+"  rescore/promoted.json\n")
	got, err := publishedSums(root)
	want := bytesSum([]byte("x")) + "  data/flips.jsonl\n"
	if err != nil || string(got) != want {
		t.Fatalf("published sums = %q, %v; want %q", got, err, want)
	}
	if strings.Contains(string(got), "promoted.json") {
		t.Fatal("promotion manifest line kept")
	}
}
