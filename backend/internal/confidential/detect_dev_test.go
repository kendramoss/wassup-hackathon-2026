package confidential

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"sort"
	"testing"
)

// This test reads ONLY the development transport fixtures. It never opens a
// reserved fixture file; reserved scoring is a separate, later step.
const (
	devTransport = "../../../eval/privacy/fixtures/transport-dev.jsonl"
	devUtility   = "../../../eval/privacy/fixtures/utility-dev.jsonl"
)

type devRow struct {
	ID      string `json:"id"`
	Payload string `json:"payload"`
	Planted []struct {
		Class      string `json:"class"`
		Start, End int
	} `json:"planted"`
	Preserved []struct{ Start, End int } `json:"preserved"`
	Controls  []struct{ Start, End int } `json:"controls"`
}

func loadDev(t *testing.T) []devRow { return loadDevFile(t, devTransport) }

func loadDevFile(t *testing.T, path string) []devRow {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows []devRow
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var r devRow
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, r)
	}
	return rows
}

// runeToByte converts the fixture's code-point offsets to byte offsets.
func runeToByte(s string, i int) int {
	n := 0
	for b := range s {
		if n == i {
			return b
		}
		n++
	}
	return len(s)
}

type dev struct{ planted, covered, preservedHit, controlHit, preservedTotal, controlTotal int }

func measureDev(t *testing.T, d *Detector) (map[string]*dev, int) {
	t.Helper()
	by := map[string]*dev{}
	rows := loadDev(t)
	for _, r := range rows {
		res, err := d.Detect(context.Background(), r.Payload, nil)
		if err != nil {
			t.Fatal(err)
		}
		over := func(a, b int) bool {
			for _, s := range res.Spans {
				if s.Start < b && a < s.End {
					return true
				}
			}
			return false
		}
		cov := func(a, b int) bool {
			for _, s := range res.Spans {
				if s.Start <= a && s.End >= b {
					return true
				}
			}
			return false
		}
		for _, p := range r.Planted {
			x := by[p.Class]
			if x == nil {
				x = &dev{}
				by[p.Class] = x
			}
			x.planted++
			if cov(runeToByte(r.Payload, p.Start), runeToByte(r.Payload, p.End)) {
				x.covered++
			}
		}
		x := by["_legal_preserved"]
		if x == nil {
			x = &dev{}
			by["_legal_preserved"] = x
		}
		for _, p := range r.Preserved {
			x.preservedTotal++
			if over(runeToByte(r.Payload, p.Start), runeToByte(r.Payload, p.End)) {
				x.preservedHit++
			}
		}
		for _, p := range r.Controls {
			x.controlTotal++
			if over(runeToByte(r.Payload, p.Start), runeToByte(r.Payload, p.End)) {
				x.controlHit++
			}
		}
	}
	return by, len(rows)
}

func TestDevTransportMeasurement(t *testing.T) {
	for _, tc := range []struct {
		name string
		d    *Detector
	}{{"patterns+roles", NewDetector(nil)}, {"patterns+roles+NER", NewDetector(NewNER())}} {
		by, n := measureDev(t, tc.d)
		var keys []string
		for k := range by {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		t.Logf("%s over %d development rows", tc.name, n)
		for _, k := range keys {
			v := by[k]
			if k == "_legal_preserved" {
				t.Logf("  legal atoms redacted: %d/%d; false-positive controls redacted: %d/%d", v.preservedHit, v.preservedTotal, v.controlHit, v.controlTotal)
				if v.preservedHit != 0 || v.controlHit != 0 {
					t.Errorf("%s: legal atoms or controls were redacted", tc.name)
				}
				continue
			}
			t.Logf("  %-18s covered %3d/%3d (%.0f%%)", k, v.covered, v.planted, 100*float64(v.covered)/float64(v.planted))
			// Development floors, not a recall claim: the fixtures are synthetic
			// and the detector was tuned against them.
			if tc.d.ner != nil && v.covered*100 < v.planted*95 {
				t.Errorf("%s: %s coverage %d/%d below the development floor", tc.name, k, v.covered, v.planted)
			}
		}
	}
}

// TestDevUtilityMeasurement runs the detector over the development
// source-grounded rulings: legal atoms must survive, planted values must go.
// Spans that hit neither are real public party names in the ruling text (not
// labelled), so they are reported, not asserted.
func TestDevUtilityMeasurement(t *testing.T) {
	d := NewDetector(NewNER())
	rows := loadDevFile(t, devUtility)
	planted, covered, preserved, hit, unlabelled := 0, 0, 0, 0, 0
	byClass := map[Class]int{}
	for _, r := range rows {
		res, err := d.Detect(context.Background(), r.Payload, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range r.Planted {
			a, b := runeToByte(r.Payload, p.Start), runeToByte(r.Payload, p.End)
			planted++
			for _, s := range res.Spans {
				if s.Start <= a && s.End >= b {
					covered++
					break
				}
			}
		}
		for _, s := range res.Spans {
			lab := false
			for _, p := range r.Planted {
				if s.Start < runeToByte(r.Payload, p.End) && runeToByte(r.Payload, p.Start) < s.End {
					lab = true
				}
			}
			for _, p := range r.Preserved {
				if s.Start < runeToByte(r.Payload, p.End) && runeToByte(r.Payload, p.Start) < s.End {
					hit++
					lab = true
				}
			}
			if !lab {
				unlabelled++
				byClass[s.Class]++
			}
		}
		preserved += len(r.Preserved)
	}
	t.Logf("utility-dev %d rows: planted covered %d/%d; legal atoms touched by a span %d (of %d); unlabelled spans %d %v",
		len(rows), covered, planted, hit, preserved, unlabelled, byClass)
	// A few public party names in rulings contain a country word ("... Indonesia
	// Mining"); redacting the whole party takes that word with it. Bound it.
	if hit*100 > preserved {
		t.Errorf("%d of %d preserved legal atoms were redacted", hit, preserved)
	}
	if covered*100 < planted*95 {
		t.Errorf("planted coverage %d/%d below the development floor", covered, planted)
	}
}
