package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestPrivacyProgrammeKnownOverrunHaltsSharedAdmission(t *testing.T) {
	for _, statusCode := range []int{200, 429} {
		t.Run(fmt.Sprint(statusCode), func(t *testing.T) {
			helper, id, hash, ledger := temporaryProgrammeSpent(t, true, "999.9")
			before, err := os.ReadFile(ledger)
			if err != nil {
				t.Fatal(err)
			}
			programme, err := newStudyProgrammeHelper(helper, id, hash, "recording-overrun")
			if err != nil {
				t.Fatal(err)
			}
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Litellm-Response-Cost", "0.9")
				w.WriteHeader(statusCode)
				answerGateway(w)
			})
			m.cfg.Coordinator = programme
			_, err = m.Generate(studyCellContext(context.Background(), "U-D-test/original/0"), studyRequest())
			if err == nil {
				t.Fatal("overrun did not fail")
			}
			a := (*m.captureForTest)[0]
			out, err := exec.Command(helper, "status").Output()
			if err != nil {
				t.Fatal(err)
			}
			var status map[string]any
			if json.Unmarshal(out, &status) != nil {
				t.Fatal("bad status")
			}
			if status["spent_usd"] != "1000.8" || status["reserved_usd"] != "0" || status["calls_authorized"] != false || status["halted"] != true || a.CostNanos != 900_000_000 || a.ReportedCostNanos == nil || *a.ReportedCostNanos != 900_000_000 {
				t.Fatalf("known bill not durably charged/halted: status=%s receipt=%+v", out, a)
			}
			if _, err = newStudyProgrammeHelper(helper, id, hash, "new-caller"); err == nil {
				t.Fatal("new caller admitted after incident")
			}
			if _, err = programme.call(context.Background(), "incident", map[string]any{"reservation_id": a.ProgrammeReservationID, "actual_usd": "0.9", "reason": "cost_bound_exceeded"}); err != nil {
				t.Fatal("incident retry not idempotent")
			}
			final, err := os.ReadFile(ledger)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(ledger, before, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = exec.Command(helper, "status").Output(); err != nil {
				t.Fatal("restart mirror recovery failed")
			}
			recovered, _ := os.ReadFile(ledger)
			if string(recovered) != string(final) {
				t.Fatal("incident mirror not recovered exactly")
			}
		})
	}
}

func TestPrivacyProgrammeUsageBoundViolationHaltsOtherCallers(t *testing.T) {
	helper, id, hash, _ := temporaryProgramme(t, true)
	programme, err := newStudyProgrammeHelper(helper, id, hash, "recording-usage")
	if err != nil {
		t.Fatal(err)
	}
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"model":"fixture-model","choices":[{"message":{"content":"answer"}}],"usage":{"prompt_tokens":100,"completion_tokens":2000,"total_tokens":2100}}`))
	})
	m.cfg.Coordinator = programme
	if _, err = m.Generate(studyCellContext(context.Background(), "U-D-test/original/0"), studyRequest()); err == nil {
		t.Fatal("usage bound accepted")
	}
	a := (*m.captureForTest)[0]
	status, err := programme.call(context.Background(), "status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if a.CostNanos != 4_100_000 || status["spent_usd"] != "900.0041" || status["calls_authorized"] != false || status["halted"] != true || status["reserved_usd"] != "0" || a.ErrorClass != "token_bound_exceeded" {
		t.Fatalf("usage overrun not accounted/halted: %+v %+v", status, a)
	}
}

func TestPrivacyGatewayFailureNeverCapturesOperationalEnvelopes(t *testing.T) {
	for _, kind := range []string{"plain", "json", "percent", "html", "endpoint", "malformed"} {
		t.Run(kind, func(t *testing.T) {
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				secret := "synthetic-study-key"
				switch kind {
				case "json":
					secret = `\u0073ynthetic-study-key`
				case "percent":
					secret = "%73ynthetic-study-key"
				case "html":
					secret = "&#115;ynthetic-study-key"
				case "endpoint":
					secret = "http://" + r.Host + "/v1/chat/completions"
				case "malformed":
					secret = "[broken " + secret
				}
				w.WriteHeader(401)
				if kind == "malformed" {
					_, _ = w.Write([]byte(secret))
					return
				}
				_, _ = fmt.Fprintf(w, `{"error":{"debug":"%s"}}`, secret)
			})
			_, err := m.Generate(studyCellContext(context.Background(), "U-D-test/original/0"), studyRequest())
			if err == nil {
				t.Fatal("HTTP error accepted")
			}
			a := (*m.captureForTest)[0]
			if a.ResponseBody != "" || a.HTTPStatus != 401 || a.Status != "error" || !a.Sent || a.CostNanos != a.ReservedNanos {
				t.Fatalf("failure envelope captured or accounting lost: %+v", a)
			}
		})
	}
}

func TestPrivacyGatewayAllowedAnswerCannotExposeEncodedOperationalData(t *testing.T) {
	for _, encoded := range []string{"%73ynthetic-study-key", "&#115;ynthetic-study-key", string(rune(92)) + "u0073ynthetic-study-key", "%2573ynthetic-study-key"} {
		t.Run(encoded, func(t *testing.T) {
			m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"model": "fixture-model", "choices": []any{map[string]any{"message": map[string]any{"content": encoded}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}})
			})
			response, err := m.Generate(studyCellContext(context.Background(), "U-D-test/original/0"), studyRequest())
			a := (*m.captureForTest)[0]
			if err == nil || a.ResponseBody != "" || response.Text != "" || a.Status != "error" {
				t.Fatalf("encoded operational answer admitted: %+v", a)
			}
		})
	}
}

func TestPrivacyGatewaySuccessCaptureAllowsOnlyScientificFields(t *testing.T) {
	m, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"model":"fixture-model","debug":"synthetic-study-key http://%s","choices":[{"message":{"content":"legitimate manufacturing answer","debug":"synthetic-study-key"},"finish_reason":"stop","debug":"synthetic-study-key"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"debug":"synthetic-study-key"}}`, r.Host)
	})
	response, err := m.Generate(studyCellContext(context.Background(), "U-D-test/original/0"), studyRequest())
	if err != nil {
		t.Fatal(err)
	}
	a := (*m.captureForTest)[0]
	if strings.Contains(a.ResponseBody, "debug") || strings.Contains(a.ResponseBody, "synthetic-study-key") || strings.Contains(a.ResponseBody, `synthetic`) || !strings.Contains(a.ResponseBody, "legitimate manufacturing answer") || response.Text != "legitimate manufacturing answer" || a.InputTokens != 100 {
		t.Fatalf("capture not allowlisted: %+v", a)
	}
}
