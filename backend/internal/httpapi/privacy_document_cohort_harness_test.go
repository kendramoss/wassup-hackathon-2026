package httpapi

import (
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// Harness-integrity tests for the document cohort driver. They use no files,
// model or network; they pin the measurement rules the report depends on.

func TestCohortUserTextExcludesTheSystemPromptAndToolBoilerplate(t *testing.T) {
	req := llm.Request{
		System:   "Machining, heat treatment and finishing",
		Messages: []llm.Message{{Role: "user", Content: "BOILERPLATE group list: Machining\n\nTEXT:\n[1] L1: Part | Country\nL2: Gear | Peru"}},
	}
	got := cohortUserText(req)
	if strings.Contains(got, "Machining") || strings.Contains(got, "BOILERPLATE") {
		t.Fatalf("system or instruction text counted as user content: %q", got)
	}
	if !strings.Contains(got, "Peru") {
		t.Fatalf("the document text was dropped: %q", got)
	}
	pred := llm.Request{System: "Assess the manufacturing facts.", Messages: []llm.Message{{Role: "user", Content: `{"id":"c","facts":"Row 4: quantity 4 pcs","other":"Machining"}`}}}
	if g := cohortUserText(pred); g != "Row 4: quantity 4 pcs" {
		t.Fatalf("prediction user text = %q", g)
	}
}

func TestCohortFragmentMatchingIsWordBoundedAndRejectsShortOrCommonSubstrings(t *testing.T) {
	cases := []struct {
		text, frag string
		want       bool
	}{
		{"Coating by Cordelia [unclear]", "Cordelia", true},
		{"vendor Bellweather Ostrander,", "Ostrander", true},
		{"ostrander", "Ostrander", true},
		{"Ostranderish", "Ostrander", false},
		{"preOstrander", "Ostrander", false},
		{"Co", "Co", false},
		{"ann", "Ann", false},
	}
	for _, c := range cases {
		if got := cohortFragmentHit(c.text, c.frag); got != c.want {
			t.Errorf("fragment %q in %q = %v, want %v", c.frag, c.text, got, c.want)
		}
	}
}

func TestCohortLeaksSeesAPartialNameTheWholeLabelMisses(t *testing.T) {
	text := "L1: Wheel Hub | Coating by Cordelia [unclear] | Egypt"
	if got := cohortLeaks(text, []string{"Cordelia Featherstone"}, nil); len(got) != 0 {
		t.Fatalf("whole-label matching should miss the fragment (that is the old bug): %v", got)
	}
	got := cohortLeaks(text, []string{"Cordelia Featherstone"}, []string{"Cordelia", "Featherstone"})
	if len(got) != 1 || got[0] != "Cordelia" {
		t.Fatalf("partial name not caught: %v", got)
	}
}

func TestCohortPredictUsesTheDraftSourceIDNeverTheUploadReference(t *testing.T) {
	if got := cohortPredictRef(map[string]any{"source_id": "src_draft"}, "src_upload"); got != "src_draft" {
		t.Fatalf("predict reference %q", got)
	}
	if got := cohortPredictRef(map[string]any{}, "src_upload"); got != "" {
		t.Fatalf("with no draft id the stage must not run on the upload reference, got %q", got)
	}
}

func TestCohortUniqueFindingsCountOneRootOnceWithAllChannels(t *testing.T) {
	var obs []cohortObs
	for _, ch := range []string{"http extract", "mcp extract text", "mcp predict text", "provider call 0", "provider call 1"} {
		obs = append(obs, cohortObs{Key: "leak:Ostrander", Kind: "leak", Attribution: "product", Channel: ch})
	}
	obs = append(obs, cohortObs{Key: "name_redacted:Rotor Shaft", Kind: "name_redacted", Attribution: "product", Channel: "provider call 0"})
	u := cohortUnique(obs)
	if len(u) != 2 {
		t.Fatalf("unique roots = %d, want 2: %+v", len(u), u)
	}
	for _, x := range u {
		if x.Key == "leak:Ostrander" && len(x.Channels) != 5 {
			t.Errorf("channel evidence lost: %+v", x)
		}
	}
}

func TestCohortStagesCoveredCountsOnlyExecutedStages(t *testing.T) {
	r := cohortResult{Stages: map[string]cohortStage{"http_predict": {Code: 422}, "upload": {Code: 201}}}
	cov := cohortStageCoverage(r, "")
	if cov["http_predict_201"] || cov["saved_case_reloaded"] {
		t.Fatalf("a refused predict was counted as covered: %v", cov)
	}
	if !cov["upload_201"] {
		t.Fatalf("upload not covered: %v", cov)
	}
}

// ---- fix2: exact fields, physical CSV rows, OCR merge, contract scope, family

func TestCohortFactLineQuantityCannotBeSatisfiedByRowFileOrSheetDigits(t *testing.T) {
	facts := "Row 4 (file 1, sheet 1) Rotor Shaft: HTS 8483.10.5090.\nRow 5 (file 4, sheet 4) Stator: quantity 12 kg; HTS 8503.00.9520."
	row, ok := cohortFactForRow(facts, 4)
	if !ok {
		t.Fatal("row 4 line not found")
	}
	if good, why := cohortCheckFactField(row, "qty", "4"); good {
		t.Fatalf("qty 4 passed on provenance digits alone: %s", why)
	}
	if good, _ := cohortCheckFactField(row, "hts", "8483.10.5090"); !good {
		t.Fatal("the code that IS on the row must pass")
	}
	r5, _ := cohortFactForRow(facts, 5)
	if good, _ := cohortCheckFactField(r5, "qty", "4"); good {
		t.Fatal("file 4 / sheet 4 digits satisfied qty 4")
	}
}

func TestCohortFactLineCodeElsewhereDoesNotSatisfyThisRow(t *testing.T) {
	facts := "Row 4 (file 1, sheet 1) A: quantity 4 pcs.\nRow 5 (file 1, sheet 1) B: quantity 2 kg; HTS 8483.10.5090."
	r4, _ := cohortFactForRow(facts, 4)
	if good, _ := cohortCheckFactField(r4, "hts", "8483.10.5090"); good {
		t.Fatal("a code on row 5 satisfied row 4")
	}
	if good, why := cohortCheckFactField(r4, "qty", "4 "); good {
		t.Fatalf("inexact value accepted: %s", why)
	}
	if good, _ := cohortCheckFactField(r4, "unit", "pcs"); !good {
		t.Fatal("unit pcs on the row must pass")
	}
}

func TestCohortFactLineStatesMissingUnclearAndCostLabel(t *testing.T) {
	facts := "Row 4 (file 1, sheet 1) W: unit pcs; quantity \"n/a\" (unclear); unit cost (Unit cost (USD)) not given; HTS 7318.22.0000; edition HTSUS 2026.\n" +
		"Row 2 (file 1, sheet 1) F: quantity 6 pcs; unit cost (Unit cost (USD)) 3.75."
	r, _ := cohortFactForRow(facts, 4)
	if f := r.Fields["qty"]; f.State != "unclear" {
		t.Errorf("qty state %+v", f)
	}
	if f := r.Fields["unit_cost"]; f.State != "missing" {
		t.Errorf("unit cost state %+v", f)
	}
	if f := r.Fields["hts_edition"]; f.Value != "HTSUS 2026" {
		t.Errorf("edition %+v", f)
	}
	r2, _ := cohortFactForRow(facts, 2)
	if f := r2.Fields["unit_cost"]; f.Value != "3.75" || !strings.Contains(f.Label, "USD") {
		t.Errorf("cost %+v", f)
	}
}

func TestCohortCSVPhysicalLinesComeFromTheRawFile(t *testing.T) {
	raw := []byte("Pump BOM\n\n\nPart,Process\nA,\"x\ny\"\nB,z\nC,w\n")
	line, ok := cohortCSVDataRowLine(raw, 1)
	if !ok || line != 5 {
		t.Fatalf("data record 1 at line %d ok=%v, want 5", line, ok)
	}
	if line, _ := cohortCSVDataRowLine(raw, 2); line != 7 {
		t.Fatalf("data record 2 at line %d, want 7 (multiline cell above)", line)
	}
	if line, _ := cohortCSVDataRowLine(raw, 3); line != 8 {
		t.Fatalf("data record 3 at line %d, want 8", line)
	}
	if _, ok := cohortCSVDataRowLine(raw, 9); ok {
		t.Fatal("an unresolvable record must report not-ok, not a guess")
	}
}

func TestCohortContractGapExemptsOnlyVerifiedFields(t *testing.T) {
	notRecognised := map[string]any{"sheets": []any{map[string]any{"sheet": float64(1), "recognised": true}, map[string]any{"sheet": float64(2), "recognised": false}}, "labels": map[string]any{"qty": "Qty"}}
	if !cohortGapVerified(notRecognised, "sheet_unrecognised:2") {
		t.Fatal("sheet 2 is unrecognised in the draft; the gap is verified")
	}
	if cohortGapVerified(notRecognised, "sheet_unrecognised:1") {
		t.Fatal("sheet 1 is recognised; a gap claim for it must NOT verify")
	}
	if !cohortGapVerified(notRecognised, "label_absent:edition") {
		t.Fatal("no edition label: verified")
	}
	withEdition := map[string]any{"labels": map[string]any{"edition": "HTS edition"}}
	if cohortGapVerified(withEdition, "label_absent:edition") {
		t.Fatal("the supported 'HTS edition' control must not verify as a gap")
	}
	if cohortGapVerified(nil, "label_absent:edition") {
		t.Fatal("no draft facts: nothing verified")
	}
}

func TestCohortHeaderFidelityFlagsMergedOCRCells(t *testing.T) {
	ocr := "=== FILE 1 PAGE 1 ===\nL1: Motor supplier costs\nL2: Item | Part | Process | Supplier | Contact Country\nL3: 1 | Motor housing | Moulding | X | Y\n"
	missing, line := cohortHeaderFidelity(ocr, []string{"Item", "Part", "Process", "Supplier", "Contact", "Country"})
	if len(missing) != 2 || missing[0] != "Contact" || missing[1] != "Country" {
		t.Fatalf("merged header cells not flagged: %v", missing)
	}
	if !strings.Contains(line, "Contact Country") {
		t.Fatalf("evidence line %q", line)
	}
	clean := "L2: Part | Process | Supplier | Contact | Country\n"
	if m, _ := cohortHeaderFidelity(clean, []string{"Part", "Process", "Supplier", "Contact", "Country"}); len(m) != 0 {
		t.Fatalf("faithful header flagged: %v", m)
	}
}

func TestCohortUploadFieldsFamilyIsPerCaseNeverGlobal(t *testing.T) {
	if f := cohortUploadFields(cohortLabel{Family: "motors_pumps_compressors"}); f["family"] != "motors_pumps_compressors" {
		t.Fatalf("given family dropped: %v", f)
	}
	if f := cohortUploadFields(cohortLabel{}); len(f) != 0 {
		t.Fatalf("no family must send no family field, got %v", f)
	}
}

func TestCohortGroupAnswerComesFromThePromptItSawNotFromLabels(t *testing.T) {
	req := llm.Request{System: "- product: the name\nFor \"group\", use one of the families given (the id).\n[X]:\n- cooling_assembly: Cooling parts\n- housing_moulding: Housings\n", Messages: []llm.Message{{Role: "user", Content: "TEXT:\n[1] L1: Part | Country\nL2: Fan | Chile"}}}
	if g := cohortGroupFromPrompt(req); g != "cooling_assembly" {
		t.Fatalf("group %q", g)
	}
	none := llm.Request{System: "intro", Messages: []llm.Message{{Role: "user", Content: "TEXT:\n[1] L1: Part"}}}
	if g := cohortGroupFromPrompt(none); g != "" {
		t.Fatalf("no group list must give an empty group, got %q", g)
	}
}
