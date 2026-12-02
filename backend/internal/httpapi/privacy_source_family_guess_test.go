package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/apikey"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/familycheck"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

type guessFamily struct {
	res   familycheck.Result
	calls int
	got   string
}

func (f *guessFamily) Check(_ context.Context, text string) (familycheck.Result, error) {
	f.calls++
	f.got = text
	return f.res, nil
}

func guessHarness(t *testing.T, f *guessFamily) (harness, *apikey.Keys) {
	t.Helper()
	keys := apikey.New(apikey.NewMemory())
	hs := newHarnessWith(t, RegimeGeneral, func(d *Deps) {
		d.APIKeys = keys
		enableWorkflowPrivacy(t, d)
		guarded := d.Privacy.GuardModel(llm.FakeText(preserveAnswer), "guess")
		d.MediaExtractor = extract.New(guarded, "m")
		d.Extractor = extract.New(guarded, "m")
		d.Engine = &importCapture{m: guarded, base: &fakeEngine{conf: .97}}
		d.Family = f
	})
	return hs, keys
}

// #1159: a parts list with no family (none chosen, none in the file, no
// hint) gets one guessed, marked "ai" with its reason and a warning, so the
// parts have groups and the plan has something to move.
func TestSourceDraftWithNoFamilyGetsAGuessedOne(t *testing.T) {
	f := &guessFamily{res: familycheck.Result{Family: "hand_tools", Confidence: 0.9, Reason: "A hand-held tool."}}
	hs, keys := guessHarness(t, f)
	key := issueSourceKey(t, keys, "owner")
	files := []upload{{"c.xlsx", xlsxMIME, preserveWorkbook(t, "")}}
	d := draftOf(t, hs, key, files, nil)
	if d["family"] != "hand_tools" || d["family_source"] != "ai" || d["family_reason"] != "A hand-held tool." {
		t.Fatalf("guess: %v/%v/%v", d["family"], d["family_source"], d["family_reason"])
	}
	if f.calls != 1 || !strings.Contains(f.got, "Document: ") {
		t.Errorf("checker calls %d, text %q", f.calls, f.got)
	}
	comps, _ := sub(t, d, "product", "components").([]any)
	if len(comps) == 0 || comps[0].(map[string]any)["group"] != "primary_metal_forming" {
		t.Errorf("a guessed family must group the rows: %v", comps)
	}
	warned := false
	for _, w := range d["warnings"].([]any) {
		warned = warned || strings.Contains(w.(string), "guessed the product family")
	}
	if !warned {
		t.Errorf("the guess must be said: %v", d["warnings"])
	}

	// A chosen family, the file's family or a hint is never replaced by a guess.
	f.calls = 0
	for name, fields := range map[string]map[string]string{"given": {"family": "battery_packs"}, "default": {"family_hint": "battery_packs"}} {
		g := draftOf(t, hs, key, files, fields)
		if g["family"] != "battery_packs" || g["family_source"] != name {
			t.Errorf("%s: %v/%v", name, g["family"], g["family_source"])
		}
	}
	if g := draftOf(t, hs, key, []upload{{"c.xlsx", xlsxMIME, preserveWorkbook(t, "battery_packs")}}, nil); g["family_source"] != "file" {
		t.Errorf("file: %v", g["family_source"])
	}
	if f.calls != 0 {
		t.Errorf("the checker ran %d times with a family already known", f.calls)
	}
}

// An unsure or "none" answer leaves the family empty, as before.
func TestSourceDraftUnsureFamilyGuessLeavesItEmpty(t *testing.T) {
	for _, res := range []familycheck.Result{{Family: "hand_tools", Confidence: 0.4}, {Family: familycheck.None, Confidence: 0.9}} {
		hs, keys := guessHarness(t, &guessFamily{res: res})
		d := draftOf(t, hs, issueSourceKey(t, keys, "owner"), []upload{{"c.xlsx", xlsxMIME, preserveWorkbook(t, "")}}, nil)
		if d["family"] != nil || d["family_source"] != nil {
			t.Errorf("%v: %v/%v", res, d["family"], d["family_source"])
		}
	}
}
