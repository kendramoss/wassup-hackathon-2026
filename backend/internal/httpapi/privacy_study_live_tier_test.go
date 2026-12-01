package httpapi

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivacyLiveSourceBoundUnexcludedTiersSettleWithoutCostHeader(t *testing.T) {
	const script = `import importlib.util,json,pathlib,sys
p=pathlib.Path(sys.argv[1]);s=importlib.util.spec_from_file_location('fixture_pricing',p/'live_admission.py');m=importlib.util.module_from_spec(s);s.loader.exec_module(m)
rows=[{'model_name':n,'litellm_params':{'model':'vertex_ai/'+n},'model_info':{'input_cost_per_token':i,'output_cost_per_token':o,'input_cost_per_token_priority':pi,'output_cost_per_token_priority':po,'max_input_tokens':1048576,'max_output_tokens':limit}} for n,i,o,pi,po,limit in [('gemini-4-argon','0.000002','0.000010','0.0000036','0.000018',1048576),('gemini-3.8-flash','0.00000075','0.00000375','0.00000135','0.00000675',65536)]]
r=m._pricing(json.loads((p/'live-profile.json').read_bytes()),m._metadata(rows),dict(m.REVIEWED_SOURCES),now='2026-11-30T00:00:00Z',ends_by=sys.argv[2]);print(json.dumps(r['forecast']))
`
	folder, err := filepath.Abs("../../../eval/privacy")
	if err != nil {
		t.Fatal("fixture source unavailable")
	}
	for _, tc := range []struct {
		name, end, alias string
		want             int64
	}{
		{"argon-before", "2026-11-30T12:00:00Z", studyAliasPrimary, 36_360_000},
		{"flash-before", "2026-11-30T12:00:00Z", studyAliasFallback, 13_635_000},
		{"argon-crossed", "2026-12-01T12:00:00Z", studyAliasPrimary, 72_720_000},
		{"flash-crossed", "2026-12-01T12:00:00Z", studyAliasFallback, 13_635_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := exec.Command("python3", "-I", "-c", script, folder, tc.end).Output()
			if err != nil {
				t.Fatal("source-bound synthetic pricing failed")
			}
			var forecast map[string]any
			if json.Unmarshal(raw, &forecast) != nil {
				t.Fatal("synthetic forecast invalid")
			}
			grant := liveFixtureGrant(t)
			ad := grant["admission"].(map[string]any)
			ad["pricing"].(map[string]any)["forecast"] = forecast
			delete(ad, "admission_sha256")
			ad["admission_sha256"] = liveFixtureHash(ad)
			envelope, _ := json.Marshal(grant)
			var captured []studyWireAttempt
			gateways, err := newStudyGatewaysFromAdmission(studyBootstrapAuthority{envelope: envelope}, func(a studyWireAttempt) error { captured = append(captured, a); return nil })
			if err != nil {
				t.Fatal("synthetic source-bound authority refused")
			}
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"model": tc.alias, "choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "synthetic manufacturing answer"}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 2000, "total_tokens": 2100}})
			}))
			defer server.Close()
			tr := server.Client().Transport.(*http.Transport).Clone()
			target := strings.TrimPrefix(server.URL, "https://")
			tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, target)
			}
			gateway := gateways[tc.alias]
			gateway.client.Transport = tr
			request := studyRequest()
			request.Model = tc.alias
			if _, err = gateway.Generate(studyCellContext(context.Background(), "U-D-tier/original/0"), request); err != nil {
				t.Fatal("owned TLS fixture request failed")
			}
			if len(captured) != 1 {
				t.Fatal("missing synthetic raw receipt")
			}
			attempt := captured[0]
			if attempt.ReportedCostNanos != nil || attempt.CostNanos != tc.want || attempt.EstimatedUsageNanos != tc.want || attempt.ChargeBasis != studyBasisUsageEstimate {
				t.Fatalf("absent-header settlement ignored an unexcluded tier: estimate=%d booked=%d want=%d", attempt.EstimatedUsageNanos, attempt.CostNanos, tc.want)
			}
		})
	}
}
