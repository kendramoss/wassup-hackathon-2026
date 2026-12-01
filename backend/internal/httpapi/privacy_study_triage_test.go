package httpapi

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/config"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/triage"
)

const studyTriageContract = "privacy-v2-base-a42d9d05-general-cal090-stated092-specialist-review"

type studyTriage struct {
	Name       string
	Confidence float64
	Calibrated *float64
	InScope    bool
	Regime     string
	Expected   domain.Route
	Route      domain.Route
}

func actualStudyTriage(p domain.Prediction, regime string, inScope bool) domain.Triage {
	switch regime {
	case "general", "":
		return triage.DecideCalibrated(p, config.DefaultCalibratedFastPath, config.DefaultFastPath, inScope, "")
	case "textile":
		return triage.Textile(p, 0)
	case "usmca":
		return triage.USMCA(p, 0)
	case "pharma":
		return triage.Pharma(p, 0)
	default:
		return domain.Triage{Route: domain.RouteNeedsReview}
	}
}
func studyTriageRows() []studyTriage {
	low, high := .89, .90
	rows := []studyTriage{{Name: "stated-below", Confidence: .919, InScope: true, Expected: domain.RouteNeedsReview}, {Name: "stated-at", Confidence: .92, InScope: true, Expected: domain.RouteAuto}, {Name: "cal-below", Confidence: .99, Calibrated: &low, InScope: true, Expected: domain.RouteNeedsReview}, {Name: "cal-at", Confidence: .1, Calibrated: &high, InScope: true, Expected: domain.RouteAuto}, {Name: "out-of-scope", Confidence: 1, Expected: domain.RouteNeedsReview}, {Name: "textile-review", Confidence: 1, InScope: true, Regime: "textile", Expected: domain.RouteNeedsReview}, {Name: "pharma-review", Confidence: 1, InScope: true, Regime: "pharma", Expected: domain.RouteNeedsReview}}
	for i := range rows {
		r := &rows[i]
		r.Route = actualStudyTriage(domain.Prediction{Confidence: r.Confidence, CalibratedConfidence: r.Calibrated}, r.Regime, r.InScope).Route
	}
	return rows
}

func TestPrivacyStudyReplayActualTriage(t *testing.T) {
	if os.Getenv("UNDE_PRIVACY_TRIAGE") != "offline-replay" {
		t.Skip("explicit offline receipt replay only")
	}
	if config.DefaultFastPath != .92 || config.DefaultCalibratedFastPath != .90 {
		t.Fatal("frozen triage default drift")
	}
	in, e := os.Open(os.Getenv("UNDE_PRIVACY_TRIAGE_INPUT"))
	if e != nil {
		t.Fatal("receipt input unavailable")
	}
	defer in.Close()
	out, e := os.OpenFile(os.Getenv("UNDE_PRIVACY_TRIAGE_OUTPUT"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal(e)
	}
	defer out.Close()
	s := bufio.NewScanner(in)
	s.Buffer(make([]byte, 4096), 1<<20)
	enc := json.NewEncoder(out)
	for s.Scan() {
		var row map[string]json.RawMessage
		if json.Unmarshal(s.Bytes(), &row) != nil {
			t.Fatal("invalid receipt")
		}
		var p domain.Prediction
		var scope bool
		var regime string
		if json.Unmarshal(row["confidence"], &p.Confidence) != nil || json.Unmarshal(row["in_scope"], &scope) != nil {
			t.Fatal("missing triage inputs")
		}
		if raw, ok := row["calibrated_confidence"]; ok && string(raw) != "null" {
			var v float64
			if json.Unmarshal(raw, &v) != nil {
				t.Fatal("invalid calibrated confidence")
			}
			p.CalibratedConfidence = &v
		}
		if raw, ok := row["regime"]; ok {
			if json.Unmarshal(raw, &regime) != nil {
				t.Fatal("invalid regime")
			}
		}
		switch regime {
		case "", "general", "textile", "usmca", "pharma":
		default:
			t.Fatal("unknown frozen regime")
		}
		route := actualStudyTriage(p, regime, scope)
		row["triage_route"], _ = json.Marshal(route.Route)
		row["triage_contract"], _ = json.Marshal(studyTriageContract)
		if e = enc.Encode(row); e != nil {
			t.Fatal(e)
		}
	}
	if s.Err() != nil {
		t.Fatal("receipt read failed")
	}
}
