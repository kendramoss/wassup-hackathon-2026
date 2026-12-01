package workflow

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
)

// decodeTables reads a stored table set strictly: no unknown field, and the
// shape and bounds are checked before any cell is looked at.
func decodeTables(v any) ([]extract.TableFact, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, confidential.ErrAmbiguousEntity
	}
	var ts []extract.TableFact
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ts); err != nil || extract.ValidateTables(ts) != nil {
		return nil, confidential.ErrAmbiguousEntity
	}
	return ts, nil
}

// projectTables projects every unit of a stored table set. Each cell is
// validated again for the role its header has now; reasons the projection
// reports are added to the unit's own.
func projectTables(p *confidential.Projector, v any) (any, error) {
	ts, err := decodeTables(v)
	if err != nil {
		return nil, err
	}
	out := make([]extract.TableFact, len(ts))
	for i, t := range ts {
		rows := make([]confidential.DocRow, len(t.Rows))
		for j, r := range t.Rows {
			rows[j] = confidential.DocRow{Row: r.Row, Kind: r.Kind, Cells: r.Cells, Span: r.Span, Text: r.Text}
		}
		pr, reasons, err := p.DocRows(rows)
		if err != nil {
			return nil, err
		}
		nt := extract.TableFact{File: t.File, Part: t.Part, Source: t.Source, Reason: t.Reason}
		for _, r := range reasons {
			dup := false
			for _, x := range nt.Reason {
				dup = dup || x == r
			}
			if !dup {
				nt.Reason = append(nt.Reason, r)
			}
		}
		for _, r := range pr {
			nt.Rows = append(nt.Rows, extract.RowFact{Row: r.Row, Kind: r.Kind, Cells: r.Cells, Span: r.Span, Text: r.Text})
		}
		out[i] = nt
	}
	return JSONValue(out)
}

// factsFromTables regenerates the model-facing document text from the
// PROJECTED tables and the projected missing-text notes, so the text and the
// tables cannot diverge and a later pass never re-reads the flattened text.
func factsFromTables(p *confidential.Projector, projected any, notes any) (string, error) {
	ts, err := decodeTables(projected)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(extract.RenderTables(ts))
	var typed strings.Builder
	for _, u := range ts {
		// The rendering of projected typed cells is the one text this process
		// can prove is typed; a raw unit was projected as legacy text and is not.
		if len(u.Rows) == 1 && u.Rows[0].Kind == extract.RowRaw {
			continue
		}
		one := extract.RenderTable(u)
		p.RegisterTypedText(one)
		typed.WriteString(one)
	}
	p.RegisterTypedText(typed.String())
	list, _ := notes.([]any)
	for _, n := range list {
		m, ok := n.(map[string]any)
		if !ok {
			continue
		}
		file, page, what := noteNumber(m, "File", "file"), noteNumber(m, "Page", "page"), noteText(m, "What", "what")
		fmt.Fprintf(&b, "\nMISSING SOURCE TEXT: FILE %d PAGE %d: %s. Do not infer missing facts.\n", file, page, what)
	}
	return b.String(), nil
}

func noteNumber(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if f, ok := m[k].(float64); ok {
			return int(f)
		}
	}
	return 0
}

func noteText(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok {
			return s
		}
	}
	return ""
}
