package media

import (
	"reflect"
	"testing"
)

// A table-like line that is not in Lines is never hidden behind an anchored,
// reason-free table: Rows, Partial and the fixed reason say it, and Covered
// tells a consumer which printed lines are structured.

func oneCellRow(i int, text string) row {
	return mkRow(i, mk(base[0], text))
}

func TestTablesWrappedOneCellRowMidTableLeavesLaterRowsUncovered(t *testing.T) {
	rows := synth(base, 5, nil)
	rows[3] = oneCellRow(3, "wrapped")
	tp := tablesOf(rows, 1, 1, nil, newProvBudget(1<<20))
	if len(tp) != 1 || tp[0].Unanchored {
		t.Fatalf("expected an anchored head: %+v", tp)
	}
	got := tp[0]
	if !got.Partial || !reflect.DeepEqual(got.Reason, []string{"skipped_rows"}) {
		t.Fatalf("rows after a one-cell row must be reported: partial=%v reason=%v", got.Partial, got.Reason)
	}
	if got.Rows != len(rows) {
		t.Fatalf("Rows = %d, want %d", got.Rows, len(rows))
	}
	for n := 1; n <= 3; n++ {
		if !got.Covered(n) {
			t.Errorf("line %d should be structured", n)
		}
	}
	for n := 4; n <= len(rows); n++ {
		if got.Covered(n) {
			t.Errorf("line %d must be left to the plain text", n)
		}
	}
}

func TestTablesContinuationSkipsOneCellRowAndSaysSo(t *testing.T) {
	first := tablesOf(synth(base, 4, nil), 1, 1, nil, newProvBudget(1<<20))[0]
	rows := synth(base, 4, nil)[1:]
	rows[1] = oneCellRow(2, "wrapped")
	for i := range rows {
		for j := range rows[i].words {
			rows[i].words[j].top = 100 * i
		}
	}
	tp := tablesOf(rows, 1, 2, &first, newProvBudget(1<<20))
	if len(tp) != 1 || tp[0].Unanchored || !tp[0].Continued {
		t.Fatalf("continuation lost: %+v", tp)
	}
	if tp[0].Covered(2) || len(tp[0].Lines) != 3 {
		t.Fatalf("the one-cell line must be uncovered: %d lines", len(tp[0].Lines))
	}
	if tp[0].Partial {
		t.Fatalf("a one-cell wrapped line is not a skipped table row: %v", tp[0].Reason)
	}
}

func TestTablesTruncationIsPartial(t *testing.T) {
	b := newProvBudget(1 << 20)
	b.words = 12
	tp := tablesOf(synth(base, 5, nil), 1, 1, nil, b)
	if len(tp) != 1 {
		t.Fatalf("%+v", tp)
	}
	if !tp[0].Partial {
		t.Fatalf("a budget cut must be marked partial: reason=%v lines=%d", tp[0].Reason, len(tp[0].Lines))
	}
}

func TestTablesFullyCoveredIsNotPartial(t *testing.T) {
	tp := tablesOf(synth(base, 4, nil), 1, 1, nil, newProvBudget(1<<20))[0]
	if tp.Partial || len(tp.Reason) != 0 || tp.Rows != 5 {
		t.Fatalf("complete table reported partial: %+v", tp)
	}
}

func TestTablesTwoCellLineAboveTheHeaderIsNotASkippedRow(t *testing.T) {
	rows := append([]row{mkRow(0, mk(100, "Title"), mk(1000, "Page"))}, synth(base, 4, nil)...)
	for i := range rows {
		for j := range rows[i].words {
			rows[i].words[j].top = 100 * i
		}
	}
	tp := tablesOf(rows, 1, 1, nil, newProvBudget(1<<20))[0]
	if tp.Unanchored || tp.Partial || len(tp.Reason) != 0 {
		t.Fatalf("a title line above the header must not make the table partial: %+v", tp)
	}
}
