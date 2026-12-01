package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	readinessbudget "github.com/kendramoss/wassup-hackathon-2026/backend/internal/readiness/budget"
)

type studyBootstrapEnvelope struct {
	Admission  json.RawMessage `json:"admission"`
	Connection struct {
		Base string `json:"base_url"`
		Key  string `json:"key"`
	} `json:"connection"`
	Helper  string          `json:"helper"`
	Profile json.RawMessage `json:"profile"`
}

func studyLiveHash(value any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(value) != nil {
		return ""
	}
	sum := sha256.Sum256(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
	return hex.EncodeToString(sum[:])
}
func studyLiveObject(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value map[string]any
	if dec.Decode(&value) != nil || value == nil || dec.Decode(new(any)) != io.EOF {
		return nil, errStudyGateway
	}
	return value, nil
}
func studyLiveString(object map[string]any, key string) string {
	value, _ := object[key].(string)
	return value
}
func studyLiveHex64(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
func studyLiveMap(object map[string]any, key string) map[string]any {
	value, _ := object[key].(map[string]any)
	return value
}
func studyLiveInt(object map[string]any, key string) int {
	value, ok := object[key].(json.Number)
	if !ok {
		return 0
	}
	n, err := value.Int64()
	if err != nil || n < 1 || n > 1_048_576 {
		return 0
	}
	return int(n)
}

// Only newStudyAdmittedRuntime acquires a live bootstrap envelope, through an
// anonymous pipe from the source-bound Python authorizer. This decoder is also
// exercised with synthetic authority and an owned TLS transport in unit tests.
type studyBootstrapAuthority struct{ envelope []byte }

func newStudyGatewaysFromAdmission(authority studyBootstrapAuthority, capture func(studyWireAttempt) error) (map[string]*studyGateway, error) {
	raw := authority.envelope
	if len(raw) > 65536 || capture == nil {
		return nil, errStudyGateway
	}
	var envelope studyBootstrapEnvelope
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&envelope) != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errStudyGateway
	}
	public, err := studyLiveObject(envelope.Admission)
	if err != nil {
		return nil, errStudyGateway
	}
	digest := studyLiveString(public, "admission_sha256")
	delete(public, "admission_sha256")
	if !studyHash.MatchString(digest) || studyLiveHash(public) != digest || public["schema_version"] != json.Number("1") || public["status"] != "ADMITTED_NOT_SENT" || (public["phase"] != "dev" && public["phase"] != "reserved") {
		return nil, errStudyGateway
	}
	end, err := time.Parse(time.RFC3339Nano, studyLiveString(public, "ends_by"))
	if err != nil || !time.Now().Before(end) {
		return nil, errStudyGateway
	}
	verified, err := time.Parse(time.RFC3339Nano, studyLiveString(public, "verified_at"))
	if err != nil || verified.After(time.Now().Add(time.Second)) || time.Since(verified) > 72*time.Hour || end.Sub(verified) > 72*time.Hour {
		return nil, errStudyGateway
	}
	connection := map[string]string{"base_url": envelope.Connection.Base, "key": envelope.Connection.Key}
	if studyLiveHash(connection) != studyLiveString(public, "connection_binding_sha256") {
		return nil, errStudyGateway
	}
	u, err := url.Parse(envelope.Connection.Base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || !strings.Contains(u.Hostname(), ".") || net.ParseIP(u.Hostname()) != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || (u.Port() != "" && u.Port() != "443") {
		return nil, errStudyGateway
	}
	config := studyLiveMap(public, "config")
	binding := studyLiveMap(public, "study_binding")
	if config == nil || studyLiveHash(config) != studyLiveString(binding, "config_sha256") {
		return nil, errStudyGateway
	}
	effective := studyLiveMap(config, "effective_protocol")
	if len(effective) < 3 || studyLiveString(effective, "preservation_role_annex_version") != "preservation-role-annex-v2" || !studyLiveHex64(studyLiveString(effective, "preservation_role_annex_sha256")) || !studyLiveHex64(studyLiveString(effective, "v1_protocol_sha256")) {
		return nil, errStudyGateway
	}
	programme := studyLiveMap(public, "programme")
	if programme["ceiling_usd"] != "1000" {
		return nil, errStudyGateway
	}
	helper, err := newStudyProgrammeHelper(envelope.Helper, studyLiveString(programme, "programme_id"), studyLiveString(programme, "coordinator_sha256"), studyLiveString(public, "run_id"))
	if err != nil {
		return nil, errStudyCoordinatorUnavailable
	}
	forecast := studyLiveMap(studyLiveMap(public, "pricing"), "forecast")
	bounds := studyRouteBounds(studyFrozenProfile.Quality)
	bounds["supplemental_raw_attempts"] = 9 * (12*bounds["general"] + bounds["planner"] + bounds["chat"] + bounds["mcp-source"] + 3*bounds["media"])
	bounds["whole_plan_raw_attempts"] = 2700*bounds["general"] + bounds["supplemental_raw_attempts"]
	actualBounds := studyLiveMap(forecast, "raw_call_bounds")
	if len(actualBounds) != len(bounds) || studyLiveInt(forecast, "whole_plan_raw_attempts") != bounds["whole_plan_raw_attempts"] {
		return nil, errStudyGateway
	}
	for key, expected := range bounds {
		if studyLiveInt(actualBounds, key) != expected {
			return nil, errStudyGateway
		}
	}
	aliases := studyLiveMap(forecast, "aliases")
	if len(aliases) != 2 {
		return nil, errStudyGateway
	}
	ceiling := 0
	for _, n := range studyRouteBounds(studyFrozenProfile.Quality) {
		if n > ceiling {
			ceiling = n
		}
	}
	gateways := map[string]*studyGateway{}
	for _, alias := range []string{studyAliasPrimary, studyAliasFallback} {
		price := studyLiveMap(aliases, alias)
		tariff := func(key string) (int64, error) {
			return readinessbudget.ParseDecimalNanos(studyLiveString(price, key), 9)
		}
		ri, e1 := tariff("reservation_input_usd_per_million")
		ro, e2 := tariff("reservation_output_usd_per_million")
		ci, e3 := tariff("charge_input_usd_per_million")
		co, e4 := tariff("charge_output_usd_per_million")
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || ri < 7_200_000_000 || ro < 36_000_000_000 {
			return nil, errStudyGateway
		}
		minimumInput, minimumOutput := int64(2_000_000_000), int64(10_000_000_000)
		const billedOutput, billableScope = 65536, "documented_normal_single_foreground_segment"
		capability := 1_048_576
		if alias == studyAliasFallback {
			minimumInput, minimumOutput, capability = 750_000_000, 3_750_000_000, 65536
		}
		if ci < minimumInput || co < minimumOutput || studyLiveInt(price, "billed_input_upper") != 1_048_576 || studyLiveInt(price, "billed_output_and_thinking_upper") != billedOutput || studyLiveInt(price, "model_capability_output_tokens") != capability || studyLiveString(price, "billable_output_scope") != billableScope || studyLiveInt(price, "outbound_output_cap") != 8192 {
			return nil, errStudyGateway
		}
		c := studyGatewayConfig{BaseURL: envelope.Connection.Base, Key: envelope.Connection.Key, Model: alias, AllowedResolved: []string{alias, "vertex_ai/" + alias}, Coordinator: helper,
			MaxInputTokens: 1_048_576, MaxOutputTokens: 8192, MaxCellAttempts: ceiling, ProfileAttemptCeiling: true, BillingMaxInputTokens: 1_048_576, BillingMaxOutputTokens: billedOutput,
			InputNanosPerMillion: ri, OutputNanosPerMillion: ro, ChargeInputNanosPerMillion: ci, ChargeOutputNanosPerMillion: co, RequireExplicitChargeRates: true, Capture: capture}
		gateway, err := newStudyGatewayTransport(c, u)
		if err != nil {
			return nil, errStudyGateway
		}
		gateway.admissionSHA, gateway.admissionUntil = digest, end
		gateways[alias] = gateway
	}
	return gateways, nil
}

func newStudyAdmittedRuntime(ctx context.Context, root string, manifest []byte, capture func(studyWireAttempt) error) (*studyRuntimeProfile, json.RawMessage, error) {
	if len(manifest) > 1048576 {
		return nil, nil, errStudyGateway
	}
	path, err := filepath.Abs(filepath.Join(root, "eval/privacy/live_admission.py"))
	if err != nil {
		return nil, nil, errStudyGateway
	}
	read, write, err := os.Pipe()
	if err != nil {
		return nil, nil, errStudyGateway
	}
	defer read.Close()
	defer write.Close()
	commandCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(commandCtx, "python3", "-I", path, "--private-fd=3")
	cmd.Stdin = bytes.NewReader(manifest)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.ExtraFiles = []*os.File{write}
	if cmd.Start() != nil {
		return nil, nil, errStudyCoordinatorUnavailable
	}
	_ = write.Close()
	raw, readErr := io.ReadAll(io.LimitReader(read, 65537))
	waitErr := cmd.Wait()
	if readErr != nil || waitErr != nil || len(raw) > 65536 {
		return nil, nil, errStudyCoordinatorUnavailable
	}
	gateways, err := newStudyGatewaysFromAdmission(studyBootstrapAuthority{envelope: raw}, capture)
	if err != nil {
		return nil, nil, err
	}
	var envelope studyBootstrapEnvelope
	if json.Unmarshal(raw, &envelope) != nil {
		return nil, nil, errStudyGateway
	}
	profile, err := newStudyRuntimeProfile(envelope.Profile, gateways)
	if err != nil {
		return nil, nil, errStudyGateway
	}
	return profile, append(json.RawMessage(nil), envelope.Admission...), nil
}
