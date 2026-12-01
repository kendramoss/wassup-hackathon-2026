package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFinal2LabelWritesPart102Subset(t *testing.T) {
	dir := t.TempDir()
	raw, facts := filepath.Join(dir, "raw"), filepath.Join(dir, "facts")
	for _, d := range []string{raw, facts} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put := func(id, text string) {
		b, _ := json.Marshal(map[string]string{"rulingNumber": id, "rulingDate": "2026-12-02T00:00:00", "collection": "NY", "subject": "Origin of a bolt seal", "text": text})
		if err := os.WriteFile(filepath.Join(raw, id+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("N1", "Dear Ms. Lee: FACTS: Seals are made in Mexico from wire of China. LAW AND ANALYSIS: Section 102.11(a)(3) applies and the wire undergoes the tariff shift. Accordingly, the country of origin will be Mexico. HOLDING: The country of origin is Mexico.")
	put("N2", "Dear Ms. Lee: FACTS: Bags are sewn in Vietnam from cloth of China. LAW AND ANALYSIS: The country of origin of the bags is Vietnam. HOLDING: The country of origin is Vietnam.")
	index := filepath.Join(dir, "probe.jsonl")
	var sb strings.Builder
	for _, id := range []string{"N1", "N2"} {
		b, _ := json.Marshal(probeRow{Ruling: id, Found: true, Saved: true, Date: "2026-12-02"})
		sb.Write(b)
		sb.WriteByte('\n')
	}
	if err := os.WriteFile(index, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.jsonl")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	out, usmca := filepath.Join(dir, "labels.jsonl"), filepath.Join(dir, "labels_usmca.jsonl")
	err := final2Label([]string{"-index", index, "-raw", raw, "-since", "2000-01-01", "-existing", empty,
		"-manual", filepath.Join(dir, "none.json"), "-facts", facts, "-out", out, "-usmca-out", usmca})
	if err != nil {
		t.Fatal(err)
	}
	all, _ := os.ReadFile(out)
	if n := strings.Count(string(all), "\n"); n != 2 {
		t.Fatalf("%d labels, want 2", n)
	}
	got, _ := os.ReadFile(usmca)
	if strings.Count(string(got), "\n") != 1 || !strings.Contains(string(got), `"ruling":"N1"`) {
		t.Fatalf("Part 102 file = %q, want only N1", got)
	}
}
