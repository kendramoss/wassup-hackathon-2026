package httpapi

import (
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
)

func tableBody(tables ...map[string]any) map[string]any {
	ts := make([]any, len(tables))
	for i, t := range tables {
		ts[i] = t
	}
	return map[string]any{"sheet_facts": map[string]any{"tables": ts}}
}

func rowsOf(t *testing.T, body any, i int) (any, bool) {
	t.Helper()
	tm := body.(map[string]any)["sheet_facts"].(map[string]any)["tables"].([]any)[i].(map[string]any)
	v, ok := tm["rows"]
	return v, ok
}

// #1180: one small spreadsheet keeps its rows, so the extract handler can
// read it with code; it fell back to the AI reader on every upload.
func TestHandlerTablesKeepOneSheetsRows(t *testing.T) {
	rows := []any{map[string]any{"row": 1, "cells": []any{"Name", "Country"}}, map[string]any{"row": 2, "cells": []any{"motor", "China"}}}
	out := withoutHandlerTables("extract", tableBody(map[string]any{"file": 1, "part": 1, "source": extract.TableSheet, "rows": rows}))
	if got, ok := rowsOf(t, out, 0); !ok || len(got.([]any)) != 2 {
		t.Fatalf("a single sheet lost its rows: %v", got)
	}
}

// Small OCR-only inputs keep rows; mixed sources still drop them.
func TestHandlerTablesDropOtherRows(t *testing.T) {
	rows := []any{map[string]any{"row": 1, "cells": []any{"a"}}}
	out := withoutHandlerTables("extract", tableBody(map[string]any{"file": 1, "part": 1, "source": extract.TableOCR, "rows": rows}))
	if got, ok := rowsOf(t, out, 0); !ok || len(got.([]any)) != len(rows) {
		t.Fatal("an OCR-only table lost its rows")
	}
	mixed := withoutHandlerTables("extract", tableBody(
		map[string]any{"file": 1, "part": 1, "source": extract.TableSheet, "rows": rows},
		map[string]any{"file": 2, "part": 1, "source": extract.TableOCR, "rows": rows}))
	if _, ok := rowsOf(t, mixed, 0); ok {
		t.Fatal("a sheet sent with a PDF kept its rows")
	}
	// A workbook's two sheets (parts and a cover sheet) keep theirs.
	two := withoutHandlerTables("extract", tableBody(
		map[string]any{"file": 1, "part": 1, "source": extract.TableSheet, "rows": rows},
		map[string]any{"file": 1, "part": 2, "source": extract.TableSheet, "rows": rows}))
	if _, ok := rowsOf(t, two, 1); !ok {
		t.Fatal("a workbook's second sheet lost its rows")
	}
}
