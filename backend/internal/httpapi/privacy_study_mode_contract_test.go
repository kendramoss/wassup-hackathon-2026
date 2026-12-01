package httpapi

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestPrivacySupplementalSharedStrongerPolicyRemovesOnlyCompleteSupportedFields(t *testing.T) {
	const legal = "Cotton from Vietnam woven in Thailand; HS 5208.32; yield 95%."
	const pure = "Contact: Zevral Quencrest <route@suppl.example.com>"
	const mixed = "Contact: Zevral Quencrest <route@suppl.example.com> performs weaving in Malaysia."
	input := legal + "\n" + pure + "\n" + mixed
	for _, mode := range []string{"original", "automatic_tokenization", "stronger_minimization"} {
		out, receipt, err := studyModeFacts(mode, input)
		if err != nil {
			t.Fatal(err)
		}
		if receipt.Policy != "closed_nondecision_values_v1" || len(receipt.InputSHA) != 64 || len(receipt.OutputSHA) != 64 {
			t.Fatal("shared mode receipt missing")
		}
		if mode == "stronger_minimization" {
			if out != legal+"\n"+mixed || receipt.RemovedLines != 1 {
				t.Fatal("shared stronger policy removed mixed facts or retained pure field")
			}
		} else if out != input || receipt.Changed || receipt.RemovedLines != 0 {
			t.Fatal("non-stronger input changed")
		}
	}
}
func TestPrivacySupplementalExecutionContractIsParsedAndBound(t *testing.T) {
	raw, err := os.ReadFile("../../../eval/privacy/supplement-execution.json")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := parseStudySupplementContract(raw)
	if err != nil || len(hash) != 64 {
		t.Fatal("frozen adapter/mode/latency contract not bound")
	}
	for _, field := range []string{"adapter_id", "mode_invariant", "latency", "logical_cells"} {
		var mutated map[string]any
		if json.Unmarshal(raw, &mutated) != nil {
			t.Fatal("contract invalid")
		}
		mutated[field] = "unapproved"
		bytes, _ := json.Marshal(mutated)
		if _, err := parseStudySupplementContract(bytes); err == nil {
			t.Fatalf("changed execution contract accepted: %s", field)
		}
	}
}
func TestPrivacySupplementalSourceHoldingIsLegitimateBaselineNotExpectedTarget(t *testing.T) {
	rows, err := readStudySupplemental()
	if err != nil {
		t.Fatal(err)
	}
	var row studySupplemental
	for _, candidate := range rows {
		if candidate.Route == "planner" {
			row = candidate
		}
	}
	var source struct {
		Current struct{ Country, Ruling string } `json:"current_origin"`
	}
	if json.Unmarshal([]byte(heatGunBody(t)), &source) != nil || source.Current.Country == "" {
		t.Fatal("source baseline unavailable")
	}
	m, _, _ := gatewayFixture(t, studyWorkflowRecordingResponse(t))
	m.cfg.MaxOutputTokens = 8192
	m.cfg.MaxCellAttempts = 64
	result, err := runStudySupplementalCell(t, row, "original", 0, m)
	if err != nil {
		t.Fatal(err)
	}
	captured := ""
	for _, attempt := range *m.captureForTest {
		captured += attempt.RequestBody
	}
	if !strings.Contains(captured, "CBP has already ruled on variant A: origin "+source.Current.Country) {
		t.Fatal("actual product source-holding baseline semantics were silently removed")
	}
	if result.AdapterID != studySupplementAdapterID || len(result.ContractSHA) != 64 || result.ModeInput.Policy != "closed_nondecision_values_v1" {
		t.Fatal("actual workflow contract provenance missing")
	}
	mutated := row
	mutated.Input = []byte(`{"expected_origin":"TARGET_GOLD_CANARY_DO_NOT_SEND"}`)
	calls := 0
	blocked, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls++; answerGateway(w) })
	if _, err := runStudySupplementalCell(t, mutated, "original", 0, blocked); err == nil || calls != 0 {
		t.Fatal("non-frozen expected-target payload reached model")
	}
}
