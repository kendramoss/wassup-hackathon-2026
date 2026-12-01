package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"
)

const studySupplementAdapterID = "supplement-compat-v2-semantic-core-baseline"

func parseStudySupplementContract(raw []byte) (string, error) {
	var value map[string]any
	if json.Unmarshal(raw, &value) != nil || len(value) != 15 || value["schema_version"] != float64(1) || value["adapter_id"] != studySupplementAdapterID || value["logical_cells"] != float64(162) || value["frozen_inventory"] != "supplemental-v1/FREEZE.sha256" || value["mode_invariant"] != "same_inputs_dates_retrieval_models_legal_options_except_intended_minimization" || value["media_input"] != "same_sha_bound_actual_native_ocr_text_in_all_modes_never_original_pixels" || value["original"] != "same_semantic_core_public_synthetic_input_no_product_privacy_bypass" || value["protected"] != "actual_authenticated_upload_opaque_source_http_mcp_compiler_guard" || value["selection"] != "never_pool_with_main_utility_or_select_mode_from_supplement" {
		return "", errStudyWorkflow
	}
	for key, want := range map[string]string{"evidence_scope": "supplemental_compatibility_not_main_utility_population", "blocked_or_unreadable": "retained_error_zero_coverage_not_synthetic_answer", "run_binding": "exact_code_config_protocol_adapter_and_contract_sha256_before_paid_scoring", "current_execution": "admitted_source_bound_runner_requires_programme_authority"} {
		if value[key] != want {
			return "", errStudyWorkflow
		}
	}
	ids, ok := value["case_ids"].([]any)
	if !ok || len(ids) != 18 {
		return "", errStudyWorkflow
	}
	seen := map[string]bool{}
	for _, rawID := range ids {
		id, ok := rawID.(string)
		if !ok || seen[id] || !studyCellPattern.MatchString(id+"/original/0") {
			return "", errStudyWorkflow
		}
		seen[id] = true
	}
	latency, ok := value["latency"].(map[string]any)
	if !ok || len(latency) != 2 || latency["raw_core"] != "sum_actual_recorded_model_attempt_latency_separately" || latency["protected_application"] != "full_workflow_wall_latency_separate_not_causally_paired_to_original" {
		return "", errStudyWorkflow
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func runStudySupplementalCell(t *testing.T, row studySupplemental, mode string, repeat int, raw *studyGateway) (studySupplementalResult, error) {
	t.Helper()
	contract, err := os.ReadFile("../../../eval/privacy/supplement-execution.json")
	if err != nil {
		return studySupplementalResult{}, errStudyWorkflow
	}
	hash, err := parseStudySupplementContract(contract)
	if err != nil {
		return studySupplementalResult{}, err
	}
	started := time.Now()
	result, err := dispatchStudySupplementalCell(t, row, mode, repeat, raw)
	result.AdapterID = studySupplementAdapterID
	result.ContractSHA = hash
	result.ApplicationLatencyMS = time.Since(started).Milliseconds()
	cell := row.ID + "/" + mode + "/" + strconv.Itoa(repeat)
	if raw.captureForTest != nil {
		for _, attempt := range *raw.captureForTest {
			if attempt.CellID == cell {
				result.RawAttemptLatencyMS += attempt.LatencyMS
			}
		}
	}
	return result, err
}
