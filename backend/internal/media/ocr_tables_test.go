package media

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Synthetic rows below are pure []row inputs, not OCR output: they pin the
// negative and bounds behaviour of the pure producer only.

const th = 28 // word height

func mk(left int, text string) word {
	return word{left: left, top: 0, w: len(text) * 14, h: th, conf: 95, text: text}
}

func mkRow(i int, ws ...word) row {
	for j := range ws {
		ws[j].top = 100 * i
	}
	return row{words: ws, top: float64(100 * i), bot: float64(100*i + th)}
}

// table with a 5-column header at the given lefts and n data rows.
func synth(lefts [5]int, n int, mutate func(i int, ws []word) []word) []row {
	rows := []row{mkRow(0, mk(lefts[0], "H0"), mk(lefts[1], "H1"), mk(lefts[2], "H2"), mk(lefts[3], "H3"), mk(lefts[4], "H4"))}
	for i := 1; i <= n; i++ {
		ws := []word{mk(lefts[0], "a"), mk(lefts[1], "b"), mk(lefts[2], "c"), mk(lefts[3], "d"), mk(lefts[4], "e")}
		if mutate != nil {
			ws = mutate(i, ws)
		}
		rows = append(rows, mkRow(i, ws...))
	}
	return rows
}

var base = [5]int{100, 400, 800, 1200, 1600}

func TestTablesAnchoredWhenAlignedAcrossRows(t *testing.T) {
	tp := tablesOf(synth(base, 4, nil), 1, 1, nil, newProvBudget(1<<20))
	if len(tp) != 1 || tp[0].Unanchored || len(tp[0].Bands) != 5 || len(tp[0].Fused) != 0 {
		t.Fatalf("aligned table not anchored: %+v", tp)
	}
	if got := len(tp[0].Lines); got != 5 {
		t.Fatalf("lines = %d", got)
	}
}

func TestTablesCrossingWordIsFused(t *testing.T) {
	rows := synth(base, 4, func(i int, ws []word) []word {
		if i == 2 { // a long word spanning the Contact anchor
			ws[2] = word{left: 800, top: 0, w: 700, h: th, conf: 95, text: "spanning"}
			ws = append(ws[:3], ws[4])
		}
		return ws
	})
	tp := tablesOf(rows, 1, 1, nil, newProvBudget(1<<20))
	if len(tp) != 1 || !tp[0].Unanchored || len(tp[0].Fused) == 0 || !reflect.DeepEqual(tp[0].Reason, []string{"fused_band"}) {
		t.Fatalf("crossing word not reported fused: %+v", tp)
	}
	if len(tp[0].Lines) != 0 {
		t.Fatal("no cells may be split when fused")
	}
}

func TestTablesInsufficientRowsUnanchored(t *testing.T) {
	tp := tablesOf(synth(base, 1, nil), 1, 1, nil, newProvBudget(1<<20))
	if len(tp) != 1 || !tp[0].Unanchored || len(tp[0].Lines) != 0 || !reflect.DeepEqual(tp[0].Reason, []string{"insufficient_rows"}) {
		t.Fatalf("one data row must not anchor: %+v", tp)
	}
}

func TestTablesRaggedLeftEdgesUnanchored(t *testing.T) {
	// skew: left edges drift 25 px per row, beyond half a word height
	rows := synth(base, 5, func(i int, ws []word) []word {
		for j := 1; j < len(ws); j++ {
			ws[j].left += 25 * i
		}
		return ws
	})
	tp := tablesOf(rows, 1, 1, nil, newProvBudget(1<<20))
	if len(tp) != 1 || !tp[0].Unanchored || len(tp[0].Lines) != 0 {
		t.Fatalf("skewed rows anchored: %+v", tp)
	}
}

func TestTablesRightAndCenterAlignedUnanchored(t *testing.T) {
	for name, shift := range map[string]func(i int, w *word){
		"right":  func(i int, w *word) { w.left += 120 - len(w.text)*14*(i%3+1) },
		"center": func(i int, w *word) { w.left += 60 - (len(w.text)*14*(i%3+1))/2 },
	} {
		rows := synth(base, 6, func(i int, ws []word) []word {
			for j := 1; j < len(ws); j++ {
				ws[j].text = ws[j].text + string(make([]byte, 0))
				for k := 0; k < i%3; k++ {
					ws[j].text += "xx"
				}
				ws[j].w = len(ws[j].text) * 14
				shift(i, &ws[j])
			}
			return ws
		})
		tp := tablesOf(rows, 1, 1, nil, newProvBudget(1<<20))
		if len(tp) != 1 || !tp[0].Unanchored || len(tp[0].Lines) != 0 {
			t.Fatalf("%s aligned rows anchored: %+v", name, tp)
		}
	}
}

func TestTablesShiftedContinuationDoesNotInheritGeometry(t *testing.T) {
	first := tablesOf(synth(base, 4, nil), 1, 1, nil, newProvBudget(1<<20))
	if len(first) != 1 || first[0].Unanchored {
		t.Fatal("setup")
	}
	var data []row
	for i := 0; i < 4; i++ {
		data = append(data, mkRow(i, mk(160, "a"), mk(460, "b"), mk(860, "c"), mk(1260, "d"), mk(1660, "e"))) // same width, shifted 60 px
	}
	got := tablesOf(data, 1, 2, &first[0], newProvBudget(1<<20))
	if len(got) != 1 || !got[0].Unanchored || len(got[0].Lines) != 0 || !reflect.DeepEqual(got[0].Reason, []string{"unanchored_continuation"}) {
		t.Fatalf("shifted continuation inherited geometry: %+v", got)
	}
}

func TestTablesAlignedContinuationInheritsOnlySameFile(t *testing.T) {
	first := tablesOf(synth(base, 4, nil), 1, 1, nil, newProvBudget(1<<20))
	var data []row
	for i := 0; i < 4; i++ {
		data = append(data, mkRow(i, mk(100, "a"), mk(400, "b"), mk(800, "c"), mk(1200, "d"), mk(1600, "e")))
	}
	same := tablesOf(data, 1, 2, &first[0], newProvBudget(1<<20))
	if len(same) != 1 || same[0].Unanchored || len(same[0].Bands) != 5 || same[0].Page != 2 {
		t.Fatalf("aligned continuation not anchored: %+v", same)
	}
	// Offered a prior from file 1, file 2 must not inherit it: it is read on
	// its own rows only (its first row stands as its own header, nothing
	// is carried over from file 1).
	other := tablesOf(data, 2, 1, &first[0], newProvBudget(1<<20))
	if len(other) != 1 || other[0].Continued || other[0].File != 2 || len(other[0].Bands[0].HeaderWords) != 1 || other[0].Bands[0].HeaderWords[0] != "a" {
		t.Fatalf("geometry transferred across files: %+v", other)
	}
}

func TestTablesBoundsAreFinite(t *testing.T) {
	rows := synth(base, 5000, nil)
	b := newProvBudget(1 << 20)
	tp := tablesOf(rows, 1, 1, nil, b)
	if len(tp) != 1 {
		t.Fatalf("tables = %d", len(tp))
	}
	if len(tp[0].Lines) > maxProvRows {
		t.Fatalf("retained %d lines, cap %d", len(tp[0].Lines), maxProvRows)
	}
	if !contains(tp[0].Reason, "truncated") {
		t.Fatalf("truncation not reported: %v", tp[0].Reason)
	}
	b2 := newProvBudget(4)
	small := tablesOf(synth(base, 4, nil), 1, 1, nil, b2)
	if len(small) != 1 || len(small[0].Lines) != 0 || !contains(small[0].Reason, "truncated") {
		t.Fatalf("byte budget not enforced: %+v", small)
	}
}

func TestTablesNeverFormatRawText(t *testing.T) {
	tp := tablesOf(synth(base, 4, nil), 1, 1, nil, newProvBudget(1<<20))
	for _, s := range []string{fmt.Sprintf("%v", tp[0]), fmt.Sprintf("%+v", tp[0]), fmt.Sprintf("%#v", tp[0]), fmt.Sprint(tp[0].Lines[1][0])} {
		for _, w := range []string{"H0", "H4"} {
			if strings.Contains(s, w) {
				t.Fatalf("formatted provenance exposes text: %s", s)
			}
		}
	}
}

func contains(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}
