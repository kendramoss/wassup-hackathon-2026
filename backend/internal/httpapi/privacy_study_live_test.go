package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func TestPrivacyLiveBootstrapPipeRejectsIncompleteManifestWithoutSending(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal("source root unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	calls := 0
	profile, public, err := newStudyAdmittedRuntime(ctx, root, []byte(`{}`), func(studyWireAttempt) error { calls++; return nil })
	if err == nil || profile != nil || public != nil || calls != 0 {
		t.Fatal("incomplete manifest crossed bootstrap authority")
	}
}

func liveFixtureHash(value any) string {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func liveFixtureGrant(t *testing.T) map[string]any {
	t.Helper()
	helper, id, hash, _ := temporaryProgramme(t, true)
	connection := map[string]string{"base_url": "https://example.com", "key": "synthetic-live-fixture-key"}
	aliases := map[string]any{}
	for _, alias := range []string{"gemini-4-argon", "gemini-3.8-flash"} {
		capability := 1048576
		ci, co := "4", "20"
		if alias == "gemini-3.8-flash" {
			capability = 65536
			ci, co = "0.75", "3.75"
		}
		aliases[alias] = map[string]any{"reservation_input_usd_per_million": "7.2", "reservation_output_usd_per_million": "36", "charge_input_usd_per_million": ci, "charge_output_usd_per_million": co, "billed_input_upper": 1048576, "billed_output_and_thinking_upper": 65536, "model_capability_output_tokens": capability, "billable_output_scope": "documented_normal_single_foreground_segment", "outbound_output_cap": 8192}
	}
	config := map[string]any{"fixture": "synthetic authority, not live evidence", "effective_protocol": map[string]any{"v1_protocol_sha256": strings.Repeat("a", 64), "preservation_role_annex_version": "preservation-role-annex-v2", "preservation_role_annex_sha256": strings.Repeat("b", 64)}}
	admission := map[string]any{"schema_version": 1, "status": "ADMITTED_NOT_SENT", "phase": "dev", "run_id": "synthetic-live-fixture", "verified_at": time.Now().UTC().Format(time.RFC3339Nano), "ends_by": time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), "study_binding": map[string]string{"config_sha256": liveFixtureHash(config)}, "programme": map[string]string{"programme_id": id, "coordinator_sha256": hash, "ceiling_usd": "1000"}, "pricing": map[string]any{"forecast": map[string]any{"aliases": aliases}}, "config": config, "connection_binding_sha256": liveFixtureHash(connection)}
	bounds := studyRouteBounds(studyFrozenProfile.Quality)
	bounds["supplemental_raw_attempts"] = 9 * (12*bounds["general"] + bounds["planner"] + bounds["chat"] + bounds["mcp-source"] + 3*bounds["media"])
	bounds["whole_plan_raw_attempts"] = 2700*bounds["general"] + bounds["supplemental_raw_attempts"]
	forecast := admission["pricing"].(map[string]any)["forecast"].(map[string]any)
	forecast["raw_call_bounds"], forecast["whole_plan_raw_attempts"] = bounds, bounds["whole_plan_raw_attempts"]
	admission["admission_sha256"] = liveFixtureHash(admission)
	return map[string]any{"admission": admission, "connection": connection, "helper": helper, "profile": map[string]any{}}
}
func TestPrivacyLiveHTTPSFactoryUsesExplicitPricesAndActualTemporaryAuthority(t *testing.T) {
	grant := liveFixtureGrant(t)
	raw, _ := json.Marshal(grant)
	var captured []studyWireAttempt
	gateways, err := newStudyGatewaysFromAdmission(studyBootstrapAuthority{envelope: raw}, func(a studyWireAttempt) error { captured = append(captured, a); return nil })
	if err != nil {
		t.Fatal("valid synthetic authority could not construct HTTPS gateways")
	}
	g := gateways["gemini-3.8-flash"]
	if g == nil || !g.cfg.RequireExplicitChargeRates || g.cfg.ChargeInputNanosPerMillion != 750000000 || g.cfg.InputNanosPerMillion != 7200000000 || g.Provider() != "litellm-privacy-study-admitted" {
		t.Fatal("factory lost explicit model tariffs or provenance")
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model string `json:"model"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil {
			t.Error("invalid synthetic request")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		responseModel := request.Model
		if request.Model == studyAliasPrimary {
			responseModel = "vertex_ai/" + request.Model
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": responseModel, "choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": `{"origin_country":"Mexico","essential_character":"motor","decisive_step":"assembly","confidence":0.7,"reasoning":"manufacturing"}`}, "finish_reason": "stop"}}, "usage": map[string]int{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}})
	}))
	defer server.Close()
	transport := server.Client().Transport.(*http.Transport).Clone()
	target := strings.TrimPrefix(server.URL, "https://")
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, target)
	}
	for _, gateway := range gateways {
		gateway.client.Transport = transport
	}
	request := studyRequest()
	request.Model = "gemini-3.8-flash"
	if _, err = g.Generate(studyCellContext(context.Background(), "U-D-https/original/0"), request); err != nil {
		t.Fatal("owned TLS recording request failed")
	}
	if len(captured) != 1 || captured[0].EvidenceKind != "gateway_model_receipt" || captured[0].AdmissionSHA256 == "" {
		t.Fatal("admitted raw attempt lacks immutable admission provenance")
	}
	if captured[0].ReservedNanos != 9_910_043_200 || gateways["gemini-4-argon"].cfg.BillingMaxOutputTokens != 65536 || gateways["gemini-4-argon"].cfg.MaxOutputTokens != 8192 || gateways["gemini-3.8-flash"].cfg.BillingMaxOutputTokens != 65536 {
		t.Fatal("normal foreground-segment hold arithmetic or unchanged request quality drifted")
	}
	profileRaw, _ := json.Marshal(studyFrozenProfile)
	profile, err := newStudyRuntimeProfile(profileRaw, gateways)
	if err != nil {
		t.Fatal("admitted gateways could not build source profile")
	}
	profile.recordingOperationalPacing()
	d := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	retr := &utilityRecordingRetriever{rulings: []domain.Ruling{{ID: "H000001", Date: d.Add(-24 * time.Hour), Facts: "Earlier public assembly facts.", Origin: "Mexico", Holding: "Public precedent holding."}}}
	c := domain.Case{ID: "H000003", Date: d, Facts: "Supplier: Cedar Arc Industries\nMotor assembly takes place in Mexico.", Exclude: []string{"H000003"}}
	result, err := runStudyUtilityCellProfile(t, profile, "automatic_tokenization", 0, c, retr)
	if err != nil || result.Prediction.Origin != "Mexico" || len(captured) < 2 {
		t.Fatal("admitted TLS provider did not compose with protected utility path")
	}
	for _, attempt := range captured[1:] {
		if strings.Contains(attempt.RequestBody, "Cedar Arc Industries") || attempt.AdmissionSHA256 != captured[0].AdmissionSHA256 {
			t.Fatal("protected admitted wire leaked party or lost provenance")
		}
	}
}
func TestPrivacyLiveFactoryRefusesTamperedConnectionExpiredAuthorityAndUnknownFields(t *testing.T) {
	for _, variant := range []string{"connection", "expiry", "unknown", "charge", "bounds", "capability-hold", "legacy-protocol", "scope"} {
		t.Run(variant, func(t *testing.T) {
			grant := liveFixtureGrant(t)
			ad := grant["admission"].(map[string]any)
			switch variant {
			case "connection":
				grant["connection"].(map[string]string)["base_url"] = "https://unapproved.example.invalid"
			case "expiry":
				ad["ends_by"] = time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
			case "unknown":
				grant["endpoint_override"] = "https://unapproved.example.invalid"
			case "charge":
				ad["pricing"].(map[string]any)["forecast"].(map[string]any)["aliases"].(map[string]any)["gemini-3.8-flash"].(map[string]any)["charge_input_usd_per_million"] = "0"
			case "bounds":
				ad["pricing"].(map[string]any)["forecast"].(map[string]any)["whole_plan_raw_attempts"] = 5724
			case "capability-hold":
				ad["pricing"].(map[string]any)["forecast"].(map[string]any)["aliases"].(map[string]any)["gemini-4-argon"].(map[string]any)["billed_output_and_thinking_upper"] = 1048576
			case "scope":
				ad["pricing"].(map[string]any)["forecast"].(map[string]any)["aliases"].(map[string]any)["gemini-4-argon"].(map[string]any)["billable_output_scope"] = "unbounded_long_decode"
			case "legacy-protocol":
				delete(ad["config"].(map[string]any), "effective_protocol")
				ad["study_binding"].(map[string]string)["config_sha256"] = liveFixtureHash(ad["config"])
			}
			delete(ad, "admission_sha256")
			ad["admission_sha256"] = liveFixtureHash(ad)
			raw, _ := json.Marshal(grant)
			if _, err := newStudyGatewaysFromAdmission(studyBootstrapAuthority{envelope: raw}, func(studyWireAttempt) error { return nil }); err == nil {
				t.Fatal("tampered or expired authority admitted")
			}
		})
	}
}

type studyExpiresWhileReserving struct {
	studyProgrammeCoordinator
	expire func()
}

func (c studyExpiresWhileReserving) Reserve(ctx context.Context, r studyReserveRequest) (studyReservation, error) {
	value, err := c.studyProgrammeCoordinator.Reserve(ctx, r)
	c.expire()
	return value, err
}
func TestPrivacyLiveExpiryRecheckedAfterReservationBeforeWire(t *testing.T) {
	calls := 0
	g, coordinator, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { calls++; answerGateway(w) })
	g.admissionSHA = strings.Repeat("a", 64)
	g.admissionUntil = time.Now().Add(time.Hour)
	g.cfg.Coordinator = studyExpiresWhileReserving{coordinator, func() { g.admissionUntil = time.Now().Add(-time.Second) }}
	_, err := g.Generate(studyCellContext(context.Background(), "U-D-expire/original/0"), studyRequest())
	if err == nil || calls != 0 {
		t.Fatal("expired authority reached provider after reservation")
	}
	if len(*g.captureForTest) != 1 || (*g.captureForTest)[0].Sent || (*g.captureForTest)[0].CostNanos != 0 {
		t.Fatal("known unsent expired attempt was not released")
	}
}

// #1345: a timeout is slowness, not overload, so it does not pace later calls.
func TestPrivacyLiveGatewayTimeoutDoesNotActivateCooldown(t *testing.T) {
	g, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(40 * time.Millisecond)
		answerGateway(w)
	})
	g.client.Timeout = 10 * time.Millisecond
	gate := llm.NewGate(1, time.Second)
	_, err := llm.WithPace(g, 0, gate).Generate(studyCellContext(context.Background(), "U-D-cooling/original/0"), studyRequest())
	if err == nil || gate.Cooling() {
		t.Fatal("internal HTTP timeout activated overload cooldown")
	}
}

func TestPrivacyLiveCallerCancellationDoesNotActivateCooldown(t *testing.T) {
	g, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { answerGateway(w) })
	gate := llm.NewGate(1, time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := llm.WithPace(g, 0, gate).Generate(studyCellContext(ctx, "U-D-cancel/original/0"), studyRequest())
	if err == nil || gate.Cooling() {
		t.Fatal("caller cancellation changed overload cooldown")
	}
}
