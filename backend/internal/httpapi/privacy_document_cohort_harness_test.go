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
