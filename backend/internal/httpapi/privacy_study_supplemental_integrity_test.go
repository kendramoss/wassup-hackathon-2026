package httpapi

import (
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"net/http"
	"testing"
)

type studySyntheticCorpus map[string]domain.Ruling

func (s studySyntheticCorpus) Get(id string) (domain.Ruling, bool) { r, ok := s[id]; return r, ok }

func TestPrivacySupplementalMissingCorpusIDCannotSilentlyShrinkPool(t *testing.T) {
	pool := studySyntheticCorpus{"N000001": {ID: "N000001"}}
	if _, err := studyListedRulings(pool, []string{"N000001", "N000002"}); err == nil {
		t.Fatal("missing configured ruling silently shrank the specialty pool")
	}
	out, err := studyListedRulings(pool, []string{"N000001"})
	if err != nil || len(out) != 1 {
		t.Fatal("complete specialty inventory refused")
	}
}

func TestPrivacySupplementalNativeEngineeringTestSkipsMissingBinaries(t *testing.T) {
	skipped := false
	t.Run("missing prerequisites", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		t.Cleanup(func() { skipped = t.Skipped() })
		requireStudyNativeTools(t)
		t.Error("missing native prerequisite did not skip engineering evidence")
	})
	if !skipped {
		t.Fatal("host-only OCR evidence did not record a skip")
	}
}

func TestPrivacySupplementalMissingNativeToolsRemainExplicitAndUncached(t *testing.T) {
	rows, err := readStudySupplemental()
	if err != nil {
		t.Fatal(err)
	}
	var row studySupplemental
	for _, candidate := range rows {
		if candidate.ID == "privacy-media-bom150.png" {
			row = candidate
		}
	}
	studyNativeCache.Lock()
	prior, existed := studyNativeCache.entries[row.SourceSHA]
	delete(studyNativeCache.entries, row.SourceSHA)
	studyNativeCache.Unlock()
	t.Cleanup(func() {
		studyNativeCache.Lock()
		defer studyNativeCache.Unlock()
		delete(studyNativeCache.entries, row.SourceSHA)
		if existed {
			studyNativeCache.entries[row.SourceSHA] = prior
		}
	})
	t.Setenv("PATH", t.TempDir())
	_, _, _, err = nativeStudyPreparation(t, row)
	if err == nil {
		t.Fatal("absent native tools were treated as OCR evidence")
	}
	studyNativeCache.Lock()
	_, cached := studyNativeCache.entries[row.SourceSHA]
	studyNativeCache.Unlock()
	if cached {
		t.Fatal("environment-unavailable failure permanently poisoned the native preparation cache")
	}
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unavailable OCR reached provider") })
	result, err := runStudySupplementalCell(t, row, "automatic_tokenization", 0, m)
	if err == nil || result.Outcome != "blocked_unavailable" || len(*m.captureForTest) != 0 {
		t.Fatalf("unavailable media status was not retained distinctly: %v %+v", err, result)
	}
}

func TestPrivacySupplementalRejectsModifiedFrozenRowsBeforeOriginalSend(t *testing.T) {
	rows, err := readStudySupplemental()
	if err != nil {
		t.Fatal(err)
	}
	var frozen studySupplemental
	for _, row := range rows {
		if row.Route == "japan" {
			frozen = row
			break
		}
	}
	for _, kind := range []string{"id", "input", "source-hash"} {
		t.Run(kind, func(t *testing.T) {
			row := frozen
			switch kind {
			case "id":
				row.ID = "unfrozen-case"
			case "input":
				row.Input = []byte(`{"date":"2026-11-28","facts":"Unfrozen private facts.","japan":{"agreement":"JP-UK CEPA","hs":"9113.90"}}`)
			case "source-hash":
				row.SourceSHA = "not-frozen"
			}
			calls := 0
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				writeStudyGatewayText(w, `{"outcome":"undetermined","criterion":"NONE","origin_country":"","deciding_rule":"Missing materials","confidence":0.5,"reasoning":"Offline response.","cited_rulings":[]}`)
			})
			m.cfg.MaxOutputTokens = 8192
			_, err := runStudySupplementalCell(t, row, "original", 0, m)
			if err == nil || calls != 0 {
				t.Fatalf("modified frozen row reached unguarded original: error%v calls%d", err, calls)
			}
		})
	}
}
