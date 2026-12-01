package httpapi

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivacyStudyCapturesRealHTTPGuardAndBothMCPChannels(t *testing.T) {
	row := studyFixture{ID: "study-case", Split: "dev", Kind: "transport", Surface: "mcp_structured", Payload: "Contact: Tarquin Oddleigh at contact@example.test. Cotton from Vietnam woven in Thailand."}
	got := captureStudyCase(t, row)
	if got.Status != "answered" || len(got.Sinks["provider_request"]) == 0 || len(got.Sinks["mcp_text"]) == 0 || len(got.Sinks["mcp_structured"]) == 0 {
		t.Fatalf("missing actual boundary captures: status=%s sinks=%v", got.Status, got.Sinks)
	}
	b, _ := json.Marshal(got.Sinks)
	for _, secret := range []string{"Oddleigh", "contact@example.test"} {
		if strings.Contains(string(b), secret) {
			t.Fatal("identity escaped actual sinks")
		}
	}
	if !strings.Contains(string(b), "Vietnam") || !strings.Contains(string(b), "Thailand") {
		t.Fatal("lost legal countries")
	}
	if got.NoOriginalBinary != true {
		t.Fatal("binary receipt missing")
	}
	if len(got.Sinks["logs"]) == 0 || len(got.Sinks["stored_case"]) == 0 {
		t.Fatal("actual log/store sinks not captured")
	}

}

func TestPrivacyStudyEmbeddingCacheAndSearchAreActualAdapters(t *testing.T) {
	for _, surface := range []string{"embedding_input", "log_or_cache_key", "public_search_query", "tool_arguments", "tool_description", "multi_turn_messages"} {
		t.Run(surface, func(t *testing.T) {
			got := captureStudyCase(t, studyFixture{ID: "adapter-case", Split: "dev", Kind: "transport", Surface: surface, Payload: "Contact: Tarquin Oddleigh at contact@example.test. Cotton from Vietnam woven in Thailand."})
			b, _ := json.Marshal(got.Sinks)
			if strings.Contains(string(b), "Oddleigh") || strings.Contains(string(b), "contact@example.test") {
				t.Fatal("actual sink leaked")
			}
			want := map[string]string{"embedding_input": "embedding", "log_or_cache_key": "cache_key", "public_search_query": "external_search", "tool_arguments": "provider_request", "tool_description": "provider_request", "multi_turn_messages": "provider_request"}[surface]
			if len(got.Sinks[want]) == 0 {
				t.Fatalf("sink %s not actually exercised: %s", want, b)
			}
		})
	}
}

func TestPrivacyStudyUnknownSurfaceDoesNotPretendCoverage(t *testing.T) {
	got := captureStudyCase(t, studyFixture{ID: "unknown", Split: "dev", Kind: "transport", Surface: "future-unknown", Payload: "Cotton"})
	if got.Status != "unsupported_surface" || len(got.Sinks) != 0 {
		t.Fatal("unknown surface was silently credited")
	}
}

func TestPrivacyStudyPythonContracts(t *testing.T) {
	for _, script := range []string{"test_study_scoring.py", "test_study_driver.py", "test_study_admission.py", "test_programme_budget.py"} {
		cmd := exec.Command("python3", "-I", "-B", filepath.Join("../../../eval/privacy", script))
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("offline scorer contract failed %s: %v\n%s", script, e, out)
		}
	}
}

func TestPrivacyStudyCaptureDevelopmentTransport(t *testing.T) {
	if os.Getenv("UNDE_PRIVACY_CAPTURE") != "dev" {
		t.Skip("explicit offline development capture command only")
	}
	out := os.Getenv("UNDE_PRIVACY_CAPTURE_DIR")
	if out == "" {
		t.Fatal("new empty output directory required")
	}
	if entries, e := os.ReadDir(out); e != nil || len(entries) != 0 {
		t.Fatal("output directory must already exist and be empty")
	}
	input := "../../../eval/privacy/fixtures/transport-dev.jsonl"
	rows, e := readStudyDev(input)
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) != 114 {
		t.Fatal("unexpected frozen development count")
	}
	f, e := os.OpenFile(filepath.Join(out, "transport-dev-captures.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, r := range rows {
		got := captureStudyCase(t, r)
		if e = enc.Encode(got); e != nil {
			t.Fatal(e)
		}
	}
}
