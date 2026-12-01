package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/caseagent"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/retrieval"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/verifier"
)

type studyDeadlineTransport struct {
	inner    http.RoundTripper
	mu       *sync.Mutex
	observed *[]time.Duration
}

func (t studyDeadlineTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if deadline, ok := request.Context().Deadline(); ok {
		t.mu.Lock()
		*t.observed = append(*t.observed, time.Until(deadline))
		t.mu.Unlock()
	}
	return t.inner.RoundTrip(request)
}

func TestPrivacyGatewayHonorsTrustedPerRoleTimeoutWithoutChangingRequest(t *testing.T) {
	model, _, _ := gatewayFixture(t, func(w http.ResponseWriter, r *http.Request) { answerGateway(w) })
	var mu sync.Mutex
	var observed []time.Duration
	model.client.Transport = studyDeadlineTransport{inner: model.client.Transport, mu: &mu, observed: &observed}
	ctx := context.WithValue(studyCellContext(context.Background(), "U-D-role/original/0"), studyRequestTimeoutKey{}, 45*time.Second)
	if _, err := model.Generate(ctx, studyRequest()); err != nil {
		t.Fatal(err)
	}
	if len(observed) != 1 || observed[0] < 44*time.Second || observed[0] > 45*time.Second {
		t.Fatalf("trusted role timeout ignored: %v", observed)
	}
	parent, cancel := context.WithTimeout(studyCellContext(context.Background(), "U-D-role/original/1"), 5*time.Second)
	defer cancel()
	observed = nil
	if _, err := model.Generate(context.WithValue(parent, studyRequestTimeoutKey{}, 45*time.Second), studyRequest()); err != nil {
		t.Fatal(err)
	}
	if len(observed) != 1 || observed[0] > 5*time.Second {
		t.Fatalf("role timeout extended a shorter parent deadline: %v", observed)
	}
}

func TestPrivacyGatewayBodyReadTimeoutKeepsFallbackEligibilityAndCancellationStaysDistinct(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "4096")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}
	fallbackCalls := 0
	fallback := &llm.Fake{Respond: func(llm.Request) (llm.Response, error) {
		fallbackCalls++
		return llm.Response{Text: "fallback answered", ModelID: "fallback-model"}, nil
	}}
	model, _, _ := gatewayFixture(t, handler)
	stack := llm.WithFallback(model, fallback, "fallback-model")
	timed := context.WithValue(studyCellContext(context.Background(), "U-D-body/original/0"), studyRequestTimeoutKey{}, 150*time.Millisecond)
	response, err := stack.Generate(timed, studyRequest())
	if err != nil || response.Text != "fallback answered" || fallbackCalls != 1 {
		t.Fatalf("post-header timeout lost configured fallback eligibility: %v calls=%d", err, fallbackCalls)
	}
	if got := *model.captureForTest; len(got) != 1 || got[0].ErrorClass != "transport_timeout" {
		t.Fatalf("body-read timeout not classified as transport timeout: %+v", got)
	}
	model, _, _ = gatewayFixture(t, handler)
	stack = llm.WithFallback(model, fallback, "fallback-model")
	cancelled, cancel := context.WithCancel(studyCellContext(context.Background(), "U-D-body/original/1"))
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	_, err = stack.Generate(context.WithValue(cancelled, studyRequestTimeoutKey{}, 30*time.Second), studyRequest())
	var netErr net.Error
	if err == nil || errors.As(err, &netErr) || fallbackCalls != 1 {
		t.Fatalf("caller cancellation was treated as a fallback-eligible timeout: %v calls=%d", err, fallbackCalls)
	}
}

func liveProfileBytes(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../../eval/privacy/live-profile.json")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPrivacyRuntimeProfileValidatesCompleteClosedSourceProfile(t *testing.T) {
	raw := liveProfileBytes(t)
	if _, err := parseStudyProfileData(raw); err != nil {
		t.Fatalf("frozen source profile rejected: %v", err)
	}
	mutate := func(edit func(map[string]any)) []byte {
		var profile map[string]any
		if json.Unmarshal(raw, &profile) != nil {
			t.Fatal("source profile unreadable")
		}
		edit(profile)
		out, _ := json.Marshal(profile)
		return out
	}
	quality := func(p map[string]any) map[string]any { return p["quality"].(map[string]any) }
	cases := map[string][]byte{
		"empty":           nil,
		"not_json":        []byte("{"),
		"trailing_data":   append(append([]byte(nil), raw...), []byte(" {}")...),
		"missing_top":     mutate(func(p map[string]any) { delete(p, "execution_policy") }),
		"extra_top":       mutate(func(p map[string]any) { p["extra"] = 1 }),
		"missing_quality": mutate(func(p map[string]any) { delete(quality(p), "shared_retries") }),
		"extra_quality":   mutate(func(p map[string]any) { quality(p)["unreviewed"] = 1 }),
		"missing_model":   mutate(func(p map[string]any) { delete(p["models"].(map[string]any), "fallback") }),
		"extra_model":     mutate(func(p map[string]any) { p["models"].(map[string]any)["other"] = "x" }),
		"case_variant_key": mutate(func(p map[string]any) {
			q := quality(p)
			q["Engine_Output_Tokens"] = q["engine_output_tokens"]
			delete(q, "engine_output_tokens")
		}),
		"float_for_int":       bytes.Replace(raw, []byte(`"engine_output_tokens": 8000`), []byte(`"engine_output_tokens": 8000.0`), 1),
		"string_for_int":      mutate(func(p map[string]any) { quality(p)["japan_output_tokens"] = "8192" }),
		"number_for_bool":     mutate(func(p map[string]any) { quality(p)["verifier_panel"] = 1 }),
		"null_value":          mutate(func(p map[string]any) { quality(p)["shared_retries"] = nil }),
		"zero_integer":        mutate(func(p map[string]any) { quality(p)["engine_attempts"] = 0 }),
		"changed_tokens":      mutate(func(p map[string]any) { quality(p)["engine_output_tokens"] = 512 }),
		"panel_off":           mutate(func(p map[string]any) { quality(p)["verifier_panel"] = false }),
		"advice_off":          mutate(func(p map[string]any) { quality(p)["near_miss_advice"] = false }),
		"changed_lease":       mutate(func(p map[string]any) { quality(p)["privacy_lease_seconds"] = 60 }),
		"changed_alias":       mutate(func(p map[string]any) { p["models"].(map[string]any)["agent"] = "gemini-4-argon" }),
		"changed_policy":      mutate(func(p map[string]any) { p["execution_policy"] = "other" }),
		"changed_schema":      mutate(func(p map[string]any) { p["schema_version"] = 2 }),
		"changed_float":       mutate(func(p map[string]any) { quality(p)["plan_confidence"] = 0.5 }),
		"changed_timeout":     mutate(func(p map[string]any) { quality(p)["fallback_timeout_seconds"] = 120 }),
		"boolean_profile":     []byte("true"),
		"empty_object":        []byte("{}"),
		"changed_evidence":    mutate(func(p map[string]any) { p["evidence_status"] = "admitted" }),
		"changed_reservation": mutate(func(p map[string]any) { p["reservation_policy"] = "recording" }),
	}
	for name, body := range cases {
		if _, err := parseStudyProfileData(body); err == nil {
			t.Errorf("%s: incomplete or altered profile accepted", name)
		}
	}
}

func TestPrivacyRuntimeProfileRouteBoundsAreFiniteCalculationsNotMeasuredUsage(t *testing.T) {
	bounds := studyRouteBounds(studyFrozenProfile.Quality)
	want := map[string]int{"general": 2, "japan": 2, "pharma": 2, "textile": 2, "part102": 2, "verifier_task": 108, "planner_search": 1448, "planner": 1450, "chat_agent": 96, "chat": 98, "mcp-source": 1546, "media": 6}
	for route, bound := range want {
		if bounds[route] != bound {
			t.Errorf("%s calculated ceiling %d, want %d", route, bounds[route], bound)
		}
	}
	if caseagent.MaxToolCalls != studyFrozenProfile.Quality.AgentToolCalls || caseagent.MaxToolCalls+studyFrozenProfile.Quality.TerminalTurnAllowance != 9 {
		t.Fatal("actual case-agent loop no longer matches the profile's tool/terminal allowance")
	}
	if planner.DefaultNearMissFloor != studyFrozenProfile.Quality.NearMissFloor || planner.DefaultNearMissMax != studyFrozenProfile.Quality.NearMissMax || planner.DefaultMaxMoves != studyFrozenProfile.Quality.PlannerMaxMoves {
		t.Fatal("planner defaults diverged from the frozen profile")
	}
}

type studyLoopSearcher struct{}

func (studyLoopSearcher) Search(context.Context, string, time.Time, map[string]bool) ([]verifier.Hit, error) {
	return nil, nil
}
func (studyLoopSearcher) Read(context.Context, string, time.Time, map[string]bool) (string, error) {
	return "", nil
}

func TestPrivacyRuntimeProfileActualVerifierLoopStaysInsideDerivedLogicalCalls(t *testing.T) {
	calls := 0
	greedy := &llm.Fake{Respond: func(llm.Request) (llm.Response, error) {
		calls++
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "c", Name: "search_rulings", Args: json.RawMessage(`{"query":"again"}`)}}}, nil
	}}
	profile := studyFrozenProfile.Quality
	options := verifier.Options{Model: studyAliasPrimary, MaxToolCalls: profile.VerifierToolCalls, MaxOutputTokens: profile.VerifierOutputTokens, Prompt: profile.VerifierPrompt}
	_, _ = verifier.New(greedy, studyLoopSearcher{}, options).Verify(context.Background(), verifier.Task{FactsA: "a", FactsB: "b", Before: time.Now()})
	if calls == 0 || calls > profile.VerifierToolCalls+profile.TerminalTurnAllowance {
		t.Fatalf("verifier single-view loop made %d logical calls outside %d+%d", calls, profile.VerifierToolCalls, profile.TerminalTurnAllowance)
	}
}

type studyProfileFixture struct {
	profile   *studyRuntimeProfile
	gateways  map[string]*studyGateway
	mu        sync.Mutex
	deadlines map[string]*[]time.Duration
	hits      map[string]int
}

// newStudyProfileFixture builds two separate loopback raw clients, one per
// alias. Each handler sees the same request; the recording response model is
// rewritten to the alias the request asked for.
func newStudyProfileFixture(t *testing.T, handlers map[string]http.HandlerFunc) *studyProfileFixture {
	t.Helper()
	f := &studyProfileFixture{gateways: map[string]*studyGateway{}, deadlines: map[string]*[]time.Duration{}, hits: map[string]int{}}
	ceiling := 0
	for _, bound := range studyRouteBounds(studyFrozenProfile.Quality) {
		if bound > ceiling {
			ceiling = bound
		}
	}
	for _, alias := range []string{studyAliasPrimary, studyAliasFallback} {
		alias := alias
		handler := handlers[alias]
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			f.hits[alias]++
			f.mu.Unlock()
			if handler == nil {
				w.WriteHeader(500)
				return
			}
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			recorder := httptest.NewRecorder()
			handler(recorder, r)
			result := recorder.Result()
			out, _ := io.ReadAll(result.Body)
			out = bytes.ReplaceAll(out, []byte(`"model":"fixture-model"`), []byte(`"model":"`+alias+`"`))
			for key, values := range result.Header {
				if key != "Content-Length" {
					w.Header()[key] = values
				}
			}
			w.WriteHeader(result.StatusCode)
			_, _ = w.Write(out)
		}))
		t.Cleanup(server.Close)
		programme := &recordingProgramme{available: 1 << 60, reserved: map[string]int64{}, settled: map[string]int64{}}
		var receipts []studyWireAttempt
		var receiptMu sync.Mutex
		gateway, err := newStudyGateway(studyGatewayConfig{BaseURL: server.URL, Key: "synthetic-study-key", Model: alias, AllowedResolved: []string{alias}, Coordinator: programme, AllowLoopback: true,
			MaxInputTokens: 40000, MaxOutputTokens: 8192, MaxCellAttempts: ceiling, ProfileAttemptCeiling: true, InputNanosPerMillion: 1_000_000_000, OutputNanosPerMillion: 2_000_000_000,
			Capture: func(a studyWireAttempt) error {
				receiptMu.Lock()
				receipts = append(receipts, a)
				receiptMu.Unlock()
				return nil
			}})
		if err != nil {
			t.Fatal(err)
		}
		gateway.captureForTest = &receipts
		gateway.client.Transport = studyDeadlineTransport{inner: gateway.client.Transport, mu: &f.mu, observed: f.deadlineSlot(alias)}
		f.gateways[alias] = gateway
	}
	profile, err := newStudyRuntimeProfile(liveProfileBytes(t), f.gateways)
	if err != nil {
		t.Fatal(err)
	}
	profile.recordingOperationalPacing()
	f.profile = profile
	return f
}
func (f *studyProfileFixture) deadlineSlot(alias string) *[]time.Duration {
	slot := new([]time.Duration)
	f.deadlines[alias] = slot
	return slot
}

func (f *studyProfileFixture) wire(alias string) []map[string]any {
	var out []map[string]any
	for _, attempt := range *f.gateways[alias].captureForTest {
		var body map[string]any
		if json.Unmarshal([]byte(attempt.RequestBody), &body) == nil {
			out = append(out, body)
		}
	}
	return out
}
func (f *studyProfileFixture) rawAttempts() int {
	return len(*f.gateways[studyAliasPrimary].captureForTest) + len(*f.gateways[studyAliasFallback].captureForTest)
}

func statusHandler(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }
}

func TestPrivacyRuntimeProfileConstructionRequiresDerivedAttemptCeilingAndSeparateAliases(t *testing.T) {
	f := newStudyProfileFixture(t, map[string]http.HandlerFunc{})
	good := map[string]*studyGateway{studyAliasPrimary: f.gateways[studyAliasPrimary], studyAliasFallback: f.gateways[studyAliasFallback]}
	if _, err := newStudyRuntimeProfile(liveProfileBytes(t), good); err != nil {
		t.Fatal(err)
	}
	primary := f.gateways[studyAliasPrimary]
	ceiling := primary.cfg.MaxCellAttempts
	primary.cfg.MaxCellAttempts = 64
	if _, err := newStudyRuntimeProfile(liveProfileBytes(t), good); err == nil {
		t.Error("recording clip of 64 accepted for profile mode")
	}
	primary.cfg.MaxCellAttempts = ceiling
	for name, gateways := range map[string]map[string]*studyGateway{
		"same_raw_client":  {studyAliasPrimary: f.gateways[studyAliasPrimary], studyAliasFallback: f.gateways[studyAliasPrimary]},
		"missing_fallback": {studyAliasPrimary: f.gateways[studyAliasPrimary]},
		"extra_alias":      {studyAliasPrimary: f.gateways[studyAliasPrimary], studyAliasFallback: f.gateways[studyAliasFallback], "other": f.gateways[studyAliasFallback]},
		"nil_gateway":      {studyAliasPrimary: f.gateways[studyAliasPrimary], studyAliasFallback: nil},
	} {
		if _, err := newStudyRuntimeProfile(liveProfileBytes(t), gateways); err == nil {
			t.Errorf("%s: unsafe construction accepted", name)
		}
	}
	if _, err := newStudyRuntimeProfile([]byte("true"), good); err == nil {
		t.Fatal("bool profile became live authority")
	}
	primary.cfg.ProfileAttemptCeiling = false
	if _, err := newStudyRuntimeProfile(liveProfileBytes(t), good); err == nil {
		t.Fatal("gateway without the profile ceiling was accepted")
	}
	primary.cfg.ProfileAttemptCeiling = true
}

func TestPrivacyActualProfileKeepsConfiguredFallbackAndComposedSharedAttemptLimit(t *testing.T) {
	f := newStudyProfileFixture(t, map[string]http.HandlerFunc{studyAliasPrimary: statusHandler(503), studyAliasFallback: func(w http.ResponseWriter, r *http.Request) { answerGateway(w) }})
	cell := "U-D-profile/original/0"
	if err := f.profile.begin(cell, "general"); err != nil {
		t.Fatal(err)
	}
	if f.profile.begin(cell, "general") == nil {
		t.Fatal("duplicate cell registration would silently reset attempt accounting")
	}
	stack, err := f.profile.model(nil, cell, "engine", true)
	if err != nil {
		t.Fatal(err)
	}
	if llm.ConfiguredFallbackModel(stack) != studyAliasFallback {
		t.Fatal("engine stack is not the concrete configured fallback composition")
	}
	request := studyRequest()
	request.Model, request.MaxOutputTokens = studyAliasPrimary, 8000
	response, err := stack.Generate(context.Background(), request)
	if err != nil || response.RequestedModel != studyAliasFallback || f.profile.terminals.attempts(cell) != 2 {
		t.Fatalf("actual stack lost configured fallback or shared accounting: %v", err)
	}
	if _, err = stack.Generate(context.Background(), request); err == nil {
		t.Fatal("combined cross-alias attempt bound was bypassed")
	}
	if len(*f.gateways[studyAliasPrimary].captureForTest) != 1 || len(*f.gateways[studyAliasFallback].captureForTest) != 1 || f.rawAttempts() != 2 {
		t.Fatal("unexpected extra raw attempts")
	}
	fallbackWire := f.wire(studyAliasFallback)[0]
	if fallbackWire["model"] != studyAliasFallback || fallbackWire["max_tokens"] != float64(8000) {
		t.Fatalf("fallback request quality setting changed: %v", fallbackWire)
	}
	deadlines := func(alias string) []time.Duration {
		f.mu.Lock()
		defer f.mu.Unlock()
		return append([]time.Duration(nil), *f.deadlines[alias]...)
	}
	if primary, fallback := deadlines(studyAliasPrimary), deadlines(studyAliasFallback); len(primary) != 1 || primary[0] > 30*time.Second || primary[0] < 29*time.Second || len(fallback) != 1 || fallback[0] > 60*time.Second || fallback[0] < 59*time.Second {
		t.Fatalf("per-role 30/60 second deadlines not applied: %v %v", primary, fallback)
	}
}

func TestPrivacyActualProfileEngineFallbackAddsNoSharedRetriesAndSharedRoleKeepsThree(t *testing.T) {
	f := newStudyProfileFixture(t, map[string]http.HandlerFunc{studyAliasPrimary: statusHandler(503), studyAliasFallback: statusHandler(503)})
	engineCell, sharedCell := "U-D-engine/original/0", "U-D-shared/original/0"
	for _, cell := range []string{engineCell, sharedCell} {
		if err := f.profile.begin(cell, "chat"); err != nil {
			t.Fatal(err)
		}
	}
	engineStack, _ := f.profile.model(nil, engineCell, "engine", true)
	request := studyRequest()
	request.Model, request.MaxOutputTokens = studyAliasPrimary, 8000
	if _, err := engineStack.Generate(context.Background(), request); err == nil || f.rawAttempts() != 2 || f.profile.terminals.attempts(engineCell) != 2 {
		t.Fatalf("engine primary+fallback made %d raw attempts (want exactly 2, no shared retries)", f.rawAttempts())
	}
	sharedStack, _ := f.profile.model(nil, sharedCell, "verifier", false)
	before := f.rawAttempts()
	if _, err := sharedStack.Generate(studyCellContext(context.Background(), sharedCell), request); err == nil || f.rawAttempts()-before != 4 || f.profile.terminals.attempts(sharedCell) != 4 {
		t.Fatalf("shared role made %d raw attempts (want 1+3 retries)", f.rawAttempts()-before)
	}
}

func TestPrivacyActualProfileSharedAttemptCeilingHoldsAcrossAliasesAndConcurrentCallers(t *testing.T) {
	f := newStudyProfileFixture(t, map[string]http.HandlerFunc{studyAliasPrimary: func(w http.ResponseWriter, r *http.Request) { answerGateway(w) }, studyAliasFallback: func(w http.ResponseWriter, r *http.Request) { answerGateway(w) }})
	cell := "U-D-concurrent/original/0"
	if err := f.profile.begin(cell, "general"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 24; i++ {
		alias := studyAliasPrimary
		if i%2 == 1 {
			alias = studyAliasFallback
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			request := studyRequest()
			request.Model = alias
			if _, err := f.profile.terminals.Generate(studyCellContext(context.Background(), cell), request); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok > 2 || f.rawAttempts() > 2 || f.profile.terminals.attempts(cell) > 2 {
		t.Fatalf("shared ceiling lost under concurrency: ok=%d raw=%d", ok, f.rawAttempts())
	}
	other := "U-D-unplanned/original/0"
	request := studyRequest()
	request.Model = studyAliasPrimary
	if _, err := f.profile.terminals.Generate(studyCellContext(context.Background(), other), request); err == nil {
		t.Fatal("unplanned cell reached a raw client")
	}
}

type studyLeaseSpy struct {
	studyModelFactory
	lease1 *time.Duration
}

func (s studyLeaseSpy) lease() time.Duration {
	value := s.studyModelFactory.lease()
	*s.lease1 = value
	return value
}

func TestPrivacyActualProfileInjectsIntoUtilityHelperOriginalAndProtected(t *testing.T) {
	for _, mode := range []string{"original", "automatic_tokenization"} {
		t.Run(mode, func(t *testing.T) {
			f := newStudyProfileFixture(t, map[string]http.HandlerFunc{studyAliasPrimary: statusHandler(503), studyAliasFallback: func(w http.ResponseWriter, r *http.Request) { answerGateway(w) }})
			d := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
			retr := &utilityRecordingRetriever{rulings: []domain.Ruling{{ID: "H000001", Date: d.Add(-24 * time.Hour), Facts: "Earlier public assembly facts.", Origin: "Mexico", Holding: "Public precedent holding."}}}
			c := domain.Case{ID: "H000003", Date: d, Facts: "Supplier: Cedar Arc Industries\nMotor assembly takes place in Mexico.", Exclude: []string{"H000003"}}
			var lease time.Duration
			var retrieved retrieval.Retriever = retr
			result, err := runStudyUtilityCellWith(t, studyLeaseSpy{studyModelFactory: f.profile, lease1: &lease}, mode, 0, c, retrieved, f.profile.settings().Engine)
			if err != nil || result.Prediction.Origin != "Mexico" {
				t.Fatalf("actual profile utility helper failed: %v %+v", err, result)
			}
			primary, fallback := f.wire(studyAliasPrimary), f.wire(studyAliasFallback)
			if len(primary) != 1 || len(fallback) != 1 || f.profile.terminals.attempts("H000003/"+mode+"/0") != 2 {
				t.Fatalf("utility did not use configured primary+fallback with shared accounting: %d %d", len(primary), len(fallback))
			}
			for _, wire := range []map[string]any{primary[0], fallback[0]} {
				if wire["max_tokens"] != float64(8000) {
					t.Fatalf("recording 512 limit survived in profile mode: %v", wire["max_tokens"])
				}
			}
			if primary[0]["model"] != studyAliasPrimary || fallback[0]["model"] != studyAliasFallback {
				t.Fatal("profile aliases not injected")
			}
			if mode == "original" && lease != 0 || mode != "original" && lease != 1800*time.Second {
				t.Fatalf("privacy lease not taken from profile: %v", lease)
			}
			if mode != "original" && (strings.Contains(string(studyProfileJSON(primary[0])), "Cedar Arc") || result.SavedCase == "") {
				t.Fatal("protected utility path lost privacy or saved-state boundary")
			}
		})
	}
}

func studyProfileJSON(v any) []byte { out, _ := json.Marshal(v); return out }

func studyProfileRow(t *testing.T, route string) studySupplemental {
	t.Helper()
	rows, err := readStudySupplemental()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Route == route {
			return row
		}
	}
	t.Fatalf("no recorded supplemental row for %s", route)
	return studySupplemental{}
}

func TestPrivacyActualProfileInjectsIntoSpecialistAndJapanDispatch(t *testing.T) {
	japanAnswer := func(w http.ResponseWriter, r *http.Request) {
		writeStudyGatewayText(w, `{"outcome":"undetermined","criterion":"NONE","origin_country":"","deciding_rule":"Recorded rule context","confidence":0.5,"reasoning":"Offline compatibility response; materials need confirmation.","cited_rulings":[]}`)
	}
	for _, tc := range []struct {
		route   string
		handler http.HandlerFunc
		tokens  float64
	}{{"japan", japanAnswer, 8192}, {"pharma", func(w http.ResponseWriter, r *http.Request) { answerGateway(w) }, 8000}} {
		for _, mode := range []string{"original", "stronger_minimization"} {
			t.Run(tc.route+"/"+mode, func(t *testing.T) {
				f := newStudyProfileFixture(t, map[string]http.HandlerFunc{studyAliasPrimary: tc.handler, studyAliasFallback: tc.handler})
				row := studyProfileRow(t, tc.route)
				result, err := dispatchStudySupplementalCellProfile(t, f.profile, row, mode, 0)
				if err != nil || (mode != "original" && result.HTTPStatus != 201) {
					t.Fatalf("profile dispatch failed: %v %+v", err, result)
				}
				wires := f.wire(studyAliasPrimary)
				if len(wires) == 0 || len(f.wire(studyAliasFallback)) != 0 {
					t.Fatalf("unexpected alias use: primary=%d fallback=%d", len(wires), len(f.wire(studyAliasFallback)))
				}
				for _, wire := range wires {
					if wire["model"] != studyAliasPrimary || wire["max_tokens"] != tc.tokens {
						t.Fatalf("%s quality/alias drifted: %v %v", tc.route, wire["model"], wire["max_tokens"])
					}
				}
				if f.profile.terminals.attempts(row.ID+"/"+mode+"/0") != f.rawAttempts() || f.rawAttempts() > f.profile.bounds[tc.route] {
					t.Fatal("shared attempt accounting disagrees with raw captures or route ceiling")
				}
			})
		}
	}
}

func TestPrivacyActualProfileInjectsIntoPlannerChatAndMCPSourceHelpers(t *testing.T) {
	for _, route := range []string{"planner", "chat", "mcp-source"} {
		t.Run(route, func(t *testing.T) {
			f := newStudyProfileFixture(t, map[string]http.HandlerFunc{studyAliasPrimary: studyWorkflowRecordingResponse(t), studyAliasFallback: studyWorkflowRecordingResponse(t)})
			row := studyProfileRow(t, route)
			result, err := dispatchStudySupplementalCellProfile(t, f.profile, row, "automatic_tokenization", 0)
			if err != nil || result.Outcome != "answered" {
				t.Fatalf("profile workflow failed: %v %+v", err, result)
			}
			cell := row.ID + "/automatic_tokenization/0"
			if f.profile.terminals.attempts(cell) != f.rawAttempts() || f.rawAttempts() > f.profile.bounds[route] {
				t.Fatalf("shared accounting/ceiling mismatch: counted=%d raw=%d", f.profile.terminals.attempts(cell), f.rawAttempts())
			}
			seenVerifier, seenAgent, seenEngine := false, false, false
			for _, wire := range f.wire(studyAliasPrimary) {
				switch wire["max_tokens"] {
				case float64(8000):
					seenEngine = true
				case float64(6000):
					seenVerifier = true
				}
			}
			for _, wire := range f.wire(studyAliasFallback) {
				if strings.Contains(string(studyProfileJSON(wire)), "get_case") && wire["model"] == studyAliasFallback && wire["max_tokens"] == float64(2000) {
					seenAgent = true
				}
			}
			if !seenEngine || route != "chat" && !seenVerifier || route != "planner" && !seenAgent {
				t.Fatalf("expected profile roles missing: engine=%v verifier=%v agent=%v", seenEngine, seenVerifier, seenAgent)
			}
			if len(f.wire(studyAliasFallback)) != 0 && route == "planner" {
				t.Fatal("planner used the case-agent alias")
			}
		})
	}
}

func TestPrivacyActualProfileInjectsIntoMediaHelper(t *testing.T) {
	requireStudyNativeTools(t)
	f := newStudyProfileFixture(t, map[string]http.HandlerFunc{studyAliasPrimary: func(w http.ResponseWriter, r *http.Request) { writeStudyGatewayText(w, studyMediaRecordingAnswer) }})
	row := studyProfileRow(t, "media")
	for _, candidate := range []string{"privacy-media-bom150.png"} {
		rows, _ := readStudySupplemental()
		for _, r := range rows {
			if r.ID == candidate {
				row = r
			}
		}
	}
	result, err := dispatchStudySupplementalCellProfile(t, f.profile, row, "automatic_tokenization", 0)
	if err != nil || result.Outcome != "answered" {
		t.Fatalf("profile media helper failed: %v %+v", err, result)
	}
	if f.rawAttempts() < 2 || f.rawAttempts() > f.profile.bounds["media"] || f.profile.terminals.attempts(row.ID+"/automatic_tokenization/0") != f.rawAttempts() {
		t.Fatalf("media attempts outside derived ceiling: %d", f.rawAttempts())
	}
}

func TestPrivacyRecordingDefaultsRemainWhenNoRuntimeProfileSupplied(t *testing.T) {
	var raw studyGateway
	raw.cfg.Model = "fixture-model"
	factory := studyRecordingModels{raw: &raw, guard: "x"}
	settings := factory.settings()
	if settings.Engine.MaxOutputTokens != 512 || settings.Panel || settings.NearMiss || settings.Planner.MaxMoves != 12 || factory.lease() != time.Minute || factory.begin("any", "any") != nil {
		t.Fatal("recording defaults changed")
	}
}
