package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"sync"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/verifier"
)

// Closed runtime-profile data. The expected value below is the Go mirror of
// eval/privacy/study_profile.py's frozen source settings; a test also compares
// it with eval/privacy/live-profile.json so neither can drift silently.
type studyProfileModels struct {
	Engine   string `json:"engine"`
	Fallback string `json:"fallback"`
	Verifier string `json:"verifier"`
	Agent    string `json:"agent"`
	Extract  string `json:"extract"`
	Router   string `json:"router"`
	NearMiss string `json:"near_miss"`
}
type studyProfileQuality struct {
	EngineOutputTokens     int     `json:"engine_output_tokens"`
	JapanOutputTokens      int     `json:"japan_output_tokens"`
	VerifierOutputTokens   int     `json:"verifier_output_tokens"`
	AgentOutputTokens      int     `json:"agent_output_tokens"`
	ExtractOutputTokens    int     `json:"extract_output_tokens"`
	NearMissOutputTokens   int     `json:"near_miss_output_tokens"`
	MapperOutputTokens     int     `json:"mapper_output_tokens"`
	PrecedentK             int     `json:"precedent_k"`
	EngineAttempts         int     `json:"engine_attempts"`
	FallbackAttempts       int     `json:"fallback_attempts"`
	SharedRetries          int     `json:"shared_retries"`
	VerifierToolCalls      int     `json:"verifier_tool_calls"`
	AgentToolCalls         int     `json:"agent_tool_calls"`
	TerminalTurnAllowance  int     `json:"terminal_turn_allowance"`
	VerifierVotes          int     `json:"verifier_votes"`
	VerifierPrompt         string  `json:"verifier_prompt"`
	VerifierPanel          bool    `json:"verifier_panel"`
	VerifierPanelLow       float64 `json:"verifier_panel_low"`
	VerifierPanelHigh      float64 `json:"verifier_panel_high"`
	PlannerMaxMoves        int     `json:"planner_max_moves"`
	PlannerConcurrency     int     `json:"planner_concurrency"`
	PlanConfidence         float64 `json:"plan_confidence"`
	NearMissAdvice         bool    `json:"near_miss_advice"`
	NearMissMax            int     `json:"near_miss_max"`
	NearMissFloor          float64 `json:"near_miss_floor"`
	FollowAdvice           bool    `json:"follow_advice"`
	MaxInFlight            int     `json:"max_in_flight"`
	PrimaryTimeoutSeconds  int     `json:"primary_timeout_seconds"`
	FallbackTimeoutSeconds int     `json:"fallback_timeout_seconds"`
	CallGapSeconds         int     `json:"call_gap_seconds"`
	CoolDownSeconds        int     `json:"cool_down_seconds"`
	PrivacyLeaseSeconds    int     `json:"privacy_lease_seconds"`
}
type studyProfileData struct {
	SchemaVersion                 int                 `json:"schema_version"`
	ProfileID                     string              `json:"profile_id"`
	Models                        studyProfileModels  `json:"models"`
	Quality                       studyProfileQuality `json:"quality"`
	Retrieval                     string              `json:"retrieval"`
	Routing                       string              `json:"routing"`
	RequestContract               string              `json:"request_contract"`
	GatewayInternalMultiplication string              `json:"gateway_internal_multiplication"`
	ReservationPolicy             string              `json:"reservation_policy"`
	ExecutionPolicy               string              `json:"execution_policy"`
	EvidenceStatus                string              `json:"evidence_status"`
}

const (
	studyAliasPrimary  = "gemini-4-argon"
	studyAliasFallback = "gemini-3.8-flash"
)

var studyFrozenProfile = studyProfileData{
	SchemaVersion: 1, ProfileID: "product-quality-gateway-study-v1",
	Models: studyProfileModels{Engine: studyAliasPrimary, Fallback: studyAliasFallback, Verifier: studyAliasPrimary, Agent: studyAliasFallback, Extract: studyAliasPrimary, Router: studyAliasFallback, NearMiss: studyAliasPrimary},
	Quality: studyProfileQuality{EngineOutputTokens: 8000, JapanOutputTokens: 8192, VerifierOutputTokens: 6000, AgentOutputTokens: 2000, ExtractOutputTokens: 6000, NearMissOutputTokens: 1500, MapperOutputTokens: 300,
		PrecedentK: 5, EngineAttempts: 1, FallbackAttempts: 1, SharedRetries: 3, VerifierToolCalls: 6, AgentToolCalls: 6, TerminalTurnAllowance: 3, VerifierVotes: 1, VerifierPrompt: "v2", VerifierPanel: true,
		VerifierPanelLow: .89, VerifierPanelHigh: .95, PlannerMaxMoves: 12, PlannerConcurrency: 8, PlanConfidence: .92, NearMissAdvice: true, NearMissMax: 2, NearMissFloor: .85, FollowAdvice: true,
		MaxInFlight: 4, PrimaryTimeoutSeconds: 30, FallbackTimeoutSeconds: 60, CallGapSeconds: 8, CoolDownSeconds: 60, PrivacyLeaseSeconds: 1800},
	Retrieval:                     "same_frozen_dated_public_corpus_and_local_verifier_search_in_all_modes",
	Routing:                       "known_frozen_general_or_specialist_stratum_not_router_accuracy",
	RequestContract:               "single_nonstreaming_http_request_no_redirect_replay_proxy_or_adapter_continuation",
	GatewayInternalMultiplication: "not_attested_normal_documented_contract_only_known_violation_halts_programme",
	ReservationPolicy:             "documented_absolute_billing_bounds_separate_from_unchanged_quality_caps",
	ExecutionPolicy:               "rolling-raw-reservation-complete-run-v1",
	EvidenceStatus:                "unexecuted_unreviewed_live_profile_no_inference_authority",
}

// parseStudyProfileData accepts only the complete closed frozen profile:
// exact key sets at every level (case-sensitive), exact JSON types and exact
// frozen values. Missing, extra, retyped or altered values are refused; there
// is no defaulting getter.
func parseStudyProfileData(raw []byte) (studyProfileData, error) {
	var profile studyProfileData
	if len(raw) == 0 || len(raw) > 1<<16 {
		return profile, errStudyGateway
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || !studySameKeys(top, studyFieldNames(reflect.TypeOf(profile))) {
		return profile, errStudyGateway
	}
	for name, typ := range map[string]reflect.Type{"models": reflect.TypeOf(studyProfileModels{}), "quality": reflect.TypeOf(studyProfileQuality{})} {
		var nested map[string]json.RawMessage
		if json.Unmarshal(top[name], &nested) != nil || !studySameKeys(nested, studyFieldNames(typ)) {
			return profile, errStudyGateway
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&profile) != nil {
		return studyProfileData{}, errStudyGateway
	}
	if _, err := decoder.Token(); err != io.EOF {
		return studyProfileData{}, errStudyGateway
	}
	if !reflect.DeepEqual(profile, studyFrozenProfile) {
		return studyProfileData{}, errStudyGateway
	}
	return profile, nil
}
func studyFieldNames(t reflect.Type) map[string]bool {
	names := map[string]bool{}
	for i := 0; i < t.NumField(); i++ {
		name := t.Field(i).Tag.Get("json")
		names[name] = true
	}
	return names
}
func studySameKeys(got map[string]json.RawMessage, want map[string]bool) bool {
	if len(got) != len(want) {
		return false
	}
	for key := range got {
		if !want[key] {
			return false
		}
	}
	return true
}

// Finite per-route raw-attempt ceilings: the Go mirror of
// study_profile.raw_call_bounds. They are conservative loop calculations used
// as enforced limits, never measured usage.
func studyRouteBounds(q studyProfileQuality) map[string]int {
	shared := q.SharedRetries + 1
	engineBound := q.EngineAttempts + q.FallbackAttempts
	views := 1
	if q.VerifierPanel {
		views = 3
	}
	verifierBound := (q.VerifierToolCalls + q.TerminalTurnAllowance) * shared * views * q.VerifierVotes
	advice := 0
	if q.NearMissAdvice {
		follow := 0
		if q.FollowAdvice {
			follow = 1
		}
		advice = q.NearMissMax * shared * (1 + follow)
	}
	follow := 0
	if q.FollowAdvice {
		follow = 1
	}
	plan := engineBound + (q.PlannerMaxMoves+follow)*(engineBound+verifierBound) + advice
	agent := (q.AgentToolCalls+q.TerminalTurnAllowance)*shared + q.AgentToolCalls*(engineBound+2*shared)
	return map[string]int{"general": engineBound, "japan": engineBound, "pharma": engineBound, "textile": engineBound, "part102": engineBound,
		"verifier_task": verifierBound, "planner_search": plan, "chat_agent": agent, "planner": engineBound + plan, "chat": engineBound + agent,
		"mcp-source": engineBound + plan + agent, "media": shared + engineBound}
}

// studyRequestTimeoutKey carries a TRUSTED per-role timeout from the profile
// to the gateway. Never derive it from user input.
type studyRequestTimeoutKey struct{}
type studyTimedTerminal struct {
	inner   llm.Model
	timeout time.Duration
}

func (m studyTimedTerminal) Provider() string { return m.inner.Provider() }
func (m studyTimedTerminal) Generate(ctx context.Context, req llm.Request) (llm.Response, error) {
	return m.inner.Generate(context.WithValue(ctx, studyRequestTimeoutKey{}, m.timeout), req)
}

// studyModelTerminals is ONE shared synchronization point across both aliases:
// every raw attempt of a planned cell is counted here before reaching the
// alias gateway, whichever alias or role it belongs to.
type studyModelTerminals struct {
	byAlias    map[string]*studyGateway
	mu         sync.Mutex
	counts     map[string]int
	limits     map[string]int
	halted     bool
	haltReason string
	execution  *studyExecutionLife
}

func (m *studyModelTerminals) Provider() string { return "litellm-privacy-study" }
func (m *studyModelTerminals) Generate(ctx context.Context, req llm.Request) (llm.Response, error) {
	cell, _ := ctx.Value(studyCellKey{}).(string)
	if m.execution != nil {
		child, done, err := m.execution.Enter(ctx, cell)
		if err != nil {
			return llm.Response{}, err
		}
		defer done()
		ctx = child
	}
	m.mu.Lock()
	gateway, ok := m.byAlias[req.Model]
	limit, planned := m.limits[cell]
	if m.halted || !ok || !planned || m.counts[cell] >= limit {
		if !m.halted {
			m.halted, m.haltReason = true, "attempt_bound_or_alias_refused"
		}
		m.mu.Unlock()
		return llm.Response{}, errStudyGateway
	}
	m.counts[cell]++
	m.mu.Unlock()
	response, err := gateway.Generate(ctx, req)
	if err != nil {
		gateway.mu.Lock()
		halted := gateway.halted
		gateway.mu.Unlock()
		if halted {
			m.mu.Lock()
			m.halted, m.haltReason = true, "gateway_integrity_halt"
			m.mu.Unlock()
		}
	}
	return response, err
}
func (m *studyModelTerminals) attempts(cell string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.counts[cell]
}

type studyComponentSettings struct {
	Engine                     engine.Options
	Verifier                   verifier.Options
	Panel                      bool
	PanelLow, PanelHigh        float64
	Votes                      int
	Planner                    planner.Options
	NearMiss, Follow           bool
	NearMissModel, MapperModel string
	NearMissTokens             int
	AgentModel, ExtractModel   string
}

// studyModelFactory is the seam the existing utility, supplemental, workflow
// and media helpers build their models through. The recording factory keeps
// the historical single-alias recording defaults; the runtime profile is the
// opt-in actual-quality composition. Neither grants inference authority.
type studyModelFactory interface {
	begin(cell, route string) error
	lease() time.Duration
	model(rt *enforce.Runtime, cell, role string, engineRole bool) (llm.Model, error)
	settings() studyComponentSettings
}

type studyRecordingModels struct {
	raw   *studyGateway
	guard string
}

func (f studyRecordingModels) begin(string, string) error { return nil }
func (f studyRecordingModels) lease() time.Duration       { return time.Minute }
func (f studyRecordingModels) model(rt *enforce.Runtime, cell, _ string, _ bool) (llm.Model, error) {
	var m llm.Model = studyCellModel{inner: f.raw, cell: cell}
	if rt != nil {
		m = rt.GuardModel(m, f.guard)
	}
	return m, nil
}
func (f studyRecordingModels) settings() studyComponentSettings {
	id := f.raw.cfg.Model
	return studyComponentSettings{Engine: engine.Options{Model: id, K: 5, MaxOutputTokens: 512},
		Verifier: verifier.Options{Model: id, MaxToolCalls: 6, MaxOutputTokens: 6000, Prompt: "v2"}, PanelLow: .89, PanelHigh: .95, Votes: 1,
		Planner:       planner.Options{PlanConfidence: .92, Concurrency: 8, MaxMoves: 12},
		NearMissModel: id, MapperModel: id, AgentModel: id, ExtractModel: id}
}

type studyRuntimeProfile struct {
	data       studyProfileData
	bounds     map[string]int
	terminals  *studyModelTerminals
	gate       *llm.Gate
	gap        time.Duration
	retryDelay time.Duration
}

// newStudyRuntimeProfile validates the COMPLETE closed profile before any
// construction. gateways must be exactly the two profile aliases, each a
// separately guarded raw client whose per-cell ceiling is the finite maximum
// derived route bound (not the recording clip of 64).
func newStudyRuntimeProfile(raw []byte, gateways map[string]*studyGateway) (*studyRuntimeProfile, error) {
	data, err := parseStudyProfileData(raw)
	if err != nil {
		return nil, err
	}
	bounds := studyRouteBounds(data.Quality)
	ceiling := 0
	for _, bound := range bounds {
		if bound > ceiling {
			ceiling = bound
		}
	}
	if len(gateways) != 2 || gateways[studyAliasPrimary] == nil || gateways[studyAliasFallback] == nil || gateways[studyAliasPrimary] == gateways[studyAliasFallback] {
		return nil, errStudyGateway
	}
	for alias, gateway := range gateways {
		if gateway.cfg.Model != alias || !gateway.cfg.ProfileAttemptCeiling || gateway.cfg.MaxCellAttempts != ceiling || gateway.cfg.MaxOutputTokens < data.Quality.JapanOutputTokens {
			return nil, errStudyGateway
		}
	}
	aliases := map[string]*studyGateway{}
	for alias, gateway := range gateways {
		aliases[alias] = gateway
	}
	return &studyRuntimeProfile{data: data, bounds: bounds, retryDelay: time.Second, gap: time.Duration(data.Quality.CallGapSeconds) * time.Second,
		terminals: &studyModelTerminals{byAlias: aliases, counts: map[string]int{}, limits: map[string]int{}},
		gate:      llm.NewGate(data.Quality.MaxInFlight, time.Duration(data.Quality.CoolDownSeconds)*time.Second)}, nil
}

// recordingOperationalPacing removes ONLY operational waiting for loopback unit
// recordings; every quality setting and the in-flight cap stay frozen.
func (p *studyRuntimeProfile) recordingOperationalPacing() {
	p.gap, p.retryDelay = 0, time.Millisecond
	p.gate = llm.NewGate(p.data.Quality.MaxInFlight, 0)
}

func (p *studyRuntimeProfile) begin(cell, route string) error {
	if p == nil || p.terminals == nil {
		return errStudyGateway
	}
	bound, ok := p.bounds[route]
	if !ok || !studyCellPattern.MatchString(cell) {
		return errStudyGateway
	}
	p.terminals.mu.Lock()
	defer p.terminals.mu.Unlock()
	if _, exists := p.terminals.limits[cell]; exists {
		return errStudyGateway
	}
	p.terminals.limits[cell] = bound
	return nil
}
func (p *studyRuntimeProfile) lease() time.Duration {
	return time.Duration(p.data.Quality.PrivacyLeaseSeconds) * time.Second
}
func (p *studyRuntimeProfile) alias(role string) string {
	switch role {
	case "engine":
		return p.data.Models.Engine
	case "fallback":
		return p.data.Models.Fallback
	case "verifier":
		return p.data.Models.Verifier
	case "agent":
		return p.data.Models.Agent
	case "extract":
		return p.data.Models.Extract
	case "router":
		return p.data.Models.Router
	case "near_miss":
		return p.data.Models.NearMiss
	}
	return ""
}
func (p *studyRuntimeProfile) settings() studyComponentSettings {
	q := p.data.Quality
	return studyComponentSettings{
		Engine:   engine.Options{Model: p.data.Models.Engine, K: q.PrecedentK, MaxOutputTokens: q.EngineOutputTokens},
		Verifier: verifier.Options{Model: p.data.Models.Verifier, MaxToolCalls: q.VerifierToolCalls, MaxOutputTokens: q.VerifierOutputTokens, Prompt: q.VerifierPrompt},
		Panel:    q.VerifierPanel, PanelLow: q.VerifierPanelLow, PanelHigh: q.VerifierPanelHigh, Votes: q.VerifierVotes,
		Planner: planner.Options{PlanConfidence: q.PlanConfidence, Concurrency: q.PlannerConcurrency, MaxMoves: q.PlannerMaxMoves, Panel: q.VerifierPanel, MaxInFlight: q.MaxInFlight,
			NearMissFloor: q.NearMissFloor, NearMissMax: q.NearMissMax, FollowAdvice: q.NearMissAdvice && q.FollowAdvice},
		NearMiss: q.NearMissAdvice, Follow: q.FollowAdvice, NearMissModel: p.data.Models.NearMiss, MapperModel: p.data.Models.Verifier, NearMissTokens: q.NearMissOutputTokens,
		AgentModel: p.data.Models.Agent, ExtractModel: p.data.Models.Extract}
}

// model builds the actual concrete composition used by cmd/server: guard on
// each raw terminal, pace and retry above it, and for the engine role the
// concrete llm.WithFallback (primary attempts, then one fallback call).
func (p *studyRuntimeProfile) model(rt *enforce.Runtime, cell, role string, engineRole bool) (llm.Model, error) {
	if p == nil || p.terminals == nil || p.gate == nil || p.alias(role) == "" {
		return nil, errStudyGateway
	}
	q := p.data.Quality
	terminal := func(seconds int, guardRole string) llm.Model {
		var model llm.Model = studyTimedTerminal{inner: studyCellModel{inner: p.terminals, cell: cell}, timeout: time.Duration(seconds) * time.Second}
		if rt != nil {
			model = rt.GuardModel(model, guardRole)
		}
		return llm.WithPace(model, p.gap, p.gate)
	}
	if engineRole {
		primary := llm.WithRetry(terminal(q.PrimaryTimeoutSeconds, role), q.EngineAttempts-1, p.retryDelay)
		return llm.WithFallback(primary, terminal(q.FallbackTimeoutSeconds, role+"-fallback"), p.data.Models.Fallback), nil
	}
	return llm.WithRetry(terminal(q.PrimaryTimeoutSeconds, role), q.SharedRetries, p.retryDelay), nil
}
