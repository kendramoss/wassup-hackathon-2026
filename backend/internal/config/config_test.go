package config

import (
	"strings"
	"testing"
	"time"
)

func getenv(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func vertexEnv() map[string]string {
	return map[string]string{"GOOGLE_CLOUD_PROJECT": "wassup-hackathon-2026"}
}

func TestDefaults(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if c.FallbackEngineModel != "gemini-3.8-flash" || c.EngineAttempts != 2 || c.FallbackFastPath != 0 || c.FallbackEngineLocation != "global" {
		t.Errorf("fallback defaults = %q attempts %d fast %v loc %q", c.FallbackEngineModel, c.EngineAttempts, c.FallbackFastPath, c.FallbackEngineLocation)
	}
	off := merge(vertexEnv(), map[string]string{"FALLBACK_ENGINE_MODEL": "off"})
	if disabled, err := FromEnv(getenv(off)); err != nil || disabled.FallbackEngineModel != "" || disabled.EngineAttempts != 0 {
		t.Errorf("fallback off = %q attempts %d err %v", disabled.FallbackEngineModel, disabled.EngineAttempts, err)
	}
	fb := merge(vertexEnv(), map[string]string{"FALLBACK_ENGINE_MODEL": "tuned-flash"})
	if on, err := FromEnv(getenv(fb)); err != nil || on.EngineAttempts != 2 || on.FallbackFastPath != 0 {
		t.Errorf("fallback on = attempts %d fast %v err %v", on.EngineAttempts, on.FallbackFastPath, err)
	}
	fb["ENGINE_ATTEMPTS"] = "1"
	fb["FALLBACK_FAST_PATH"] = "0.97"
	if on, err := FromEnv(getenv(fb)); err != nil || on.EngineAttempts != 1 || on.FallbackFastPath != 0.97 {
		t.Errorf("explicit fallback = attempts %d fast %v err %v", on.EngineAttempts, on.FallbackFastPath, err)
	}
	if c.LLMProvider != ProviderVertex || c.EngineModel != "gemini-4-argon" || c.RouterModel != "gemini-3.8-flash" ||
		c.PrecedentK != 5 || c.FastPathConfidence != 0.92 || c.PlanConfidence != 0.92 || c.VerifierMaxToolCalls != 6 ||
		c.LLMTimeout != 30*time.Second || c.LLMCallGap != 0 || c.GCPLocation != "global" || c.Port != "8080" {
		t.Errorf("unexpected defaults: %+v", c)
	}
	if g, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"LLM_CALL_GAP": "8s"}))); err != nil || g.LLMCallGap != 8*time.Second || g.LLMCoolDown != time.Minute || g.LLMMaxInFlight != 0 {
		t.Errorf("LLM_CALL_GAP = %s %v, want 8s", g.LLMCallGap, err)
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"LLM_CALL_GAP": "-1s"}))); err == nil {
		t.Error("negative LLM_CALL_GAP accepted")
	}
	if c.VerifierPrompt != "v2" {
		t.Errorf("verifier prompt default = %q, want v2 (D74)", c.VerifierPrompt)
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"VERIFIER_PROMPT": "v4"}))); err == nil {
		t.Error("VERIFIER_PROMPT=v4 accepted")
	}
	if c.RateLightPerMin != 30 || c.RateHeavyPerMin != 4 || c.RateGlobalPerMin != 240 || c.AdminToken != "" {
		t.Errorf("rate/admin defaults = %d %d %d %q", c.RateLightPerMin, c.RateHeavyPerMin, c.RateGlobalPerMin, c.AdminToken)
	}
	if c.CasesDir != "../data/cases" || c.VerifierCacheDir != "../data/verifier-cache" || c.PlannerConcurrency != 8 || c.VerifierVotes != 1 {
		t.Errorf("cases/cache/concurrency/votes defaults = %q %q %d %d", c.CasesDir, c.VerifierCacheDir, c.PlannerConcurrency, c.VerifierVotes)
	}
	env := vertexEnv()
	env["CASES_DIR"], env["VERIFIER_CACHE_DIR"] = "off", "OFF"
	if off, err := FromEnv(getenv(env)); err != nil || off.CasesDir != "" || off.VerifierCacheDir != "" {
		t.Errorf("off not honoured: %q %q %v", off.CasesDir, off.VerifierCacheDir, err)
	} else if off.VerifierCacheStore != VerdictsOff {
		t.Errorf("cache store with dir off = %q", off.VerifierCacheStore)
	}
	if c.VerifierCacheStore != VerdictsFile {
		t.Errorf("local verdict cache = %q, want file", c.VerifierCacheStore)
	}
	run := map[string]string{"GOOGLE_CLOUD_PROJECT": "p", "K_SERVICE": "backend", "VERIFIER_CACHE_DIR": "/tmp/verifier-cache"}
	if cr, err := FromEnv(getenv(run)); err != nil || cr.VerifierCacheStore != VerdictsFirestore {
		t.Errorf("Cloud Run verdict cache = %q %v, want firestore (shared between instances)", cr.VerifierCacheStore, err)
	}
	run["VERIFIER_CACHE_STORE"] = "file"
	if cr, err := FromEnv(getenv(run)); err != nil || cr.VerifierCacheStore != VerdictsFile {
		t.Errorf("explicit file = %q %v", cr.VerifierCacheStore, err)
	}
	run["VERIFIER_CACHE_STORE"] = "redis"
	if _, err := FromEnv(getenv(run)); err == nil || !strings.Contains(err.Error(), "VERIFIER_CACHE_STORE") {
		t.Errorf("bad store accepted: %v", err)
	}
}

func TestValidation(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string // fragment of the error; empty means valid
	}{
		{"vertex by default", vertexEnv(), ""},
		{"litellm removed", merge(vertexEnv(), map[string]string{"LLM_PROVIDER": "litellm"}), "LiteLLM proxy was removed"},
		{"vertex ok on Cloud Run", map[string]string{"LLM_PROVIDER": "vertex", "GOOGLE_CLOUD_PROJECT": "p", "K_SERVICE": "backend"}, ""},
		{"vertex needs project", map[string]string{"LLM_PROVIDER": "Vertex"}, "GOOGLE_CLOUD_PROJECT is required"},
		{"fake ok locally", map[string]string{"LLM_PROVIDER": "fake"}, ""},
		{"fake refused on Cloud Run", map[string]string{"LLM_PROVIDER": "fake", "K_SERVICE": "x"}, "fake cannot run"},
		{"unknown provider", map[string]string{"LLM_PROVIDER": "openai"}, `got "openai"`},
		{"bad int", merge(vertexEnv(), map[string]string{"PRECEDENT_K": "five"}), `PRECEDENT_K="five" is not an integer`},
		{"zero k", merge(vertexEnv(), map[string]string{"PRECEDENT_K": "0"}), "PRECEDENT_K must be positive"},
		{"threshold above 1", merge(vertexEnv(), map[string]string{"FAST_PATH_CONFIDENCE": "1.5"}), "FAST_PATH_CONFIDENCE must be in (0, 1]"},
		{"bad duration", merge(vertexEnv(), map[string]string{"LLM_TIMEOUT": "90"}), "not a duration"},
		{"firestore needs project", map[string]string{"LLM_PROVIDER": "fake", "CASES_STORE": "firestore"}, "GOOGLE_CLOUD_PROJECT is required when CASES_STORE=firestore"},
		{"unknown cases store", merge(vertexEnv(), map[string]string{"CASES_STORE": "redis"}), "CASES_STORE must be firestore, file or memory"},
		{"bad verifier search", merge(vertexEnv(), map[string]string{"VERIFIER_SEARCH": "google"}), "VERIFIER_SEARCH must be local or cross"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := FromEnv(getenv(tt.env))
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("error %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestNonfiniteFloatSettings(t *testing.T) {
	keys := []string{
		"FALLBACK_FAST_PATH", "FAST_PATH_CONFIDENCE", "PLAN_CONFIDENCE",
		"VERIFIER_PANEL_LOW", "VERIFIER_PANEL_HIGH", "DAILY_SPEND_CAP_USD",
		"TEXTILE_FAST_PATH", "USMCA_FAST_PATH", "PHARMA_FAST_PATH", "EVAL_SLICE_BAND_MIN",
	}
	for _, key := range keys {
		for _, bad := range []string{"NaN", "Inf", "+Inf", "-Inf"} {
			t.Run(key+"="+bad, func(t *testing.T) {
				_, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{key: bad})))
				want := key + "=\"" + bad + "\" must be a finite number"
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("FromEnv(%s=%s) error = %v, want it to contain %q", key, bad, err, want)
				}
			})
		}
	}
	for v, want := range map[string]float64{"0": 0, "1.5": 1.5} {
		c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"DAILY_SPEND_CAP_USD": v})))
		if err != nil || c.DailySpendCapUSD != want {
			t.Errorf("DAILY_SPEND_CAP_USD=%s: cap %v, err %v; want %v", v, c.DailySpendCapUSD, err, want)
		}
	}
}

func merge(a, b map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func TestCasesStoreDefaults(t *testing.T) {
	local, err := FromEnv(getenv(vertexEnv()))
	if err != nil || local.CasesStore != CasesFile || local.FirestoreDatabase != "(default)" {
		t.Errorf("local default = %q %q %v", local.CasesStore, local.FirestoreDatabase, err)
	}
	run, err := FromEnv(getenv(map[string]string{"LLM_PROVIDER": "vertex", "GOOGLE_CLOUD_PROJECT": "p", "K_SERVICE": "backend"}))
	if err != nil || run.CasesStore != CasesFirestore {
		t.Errorf("Cloud Run default = %q %v", run.CasesStore, err)
	}
}

func TestRateLimitStore(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string // the store; empty means a config error
	}{
		{"local by default", vertexEnv(), RateLocal},
		{"firestore by default on Cloud Run", map[string]string{"GOOGLE_CLOUD_PROJECT": "p", "K_SERVICE": "backend"}, RateFirestore},
		{"local on Cloud Run when asked", map[string]string{"GOOGLE_CLOUD_PROJECT": "p", "K_SERVICE": "backend", "RATE_LIMIT_STORE": "local"}, RateLocal},
		{"memory on Cloud Run when asked", map[string]string{"GOOGLE_CLOUD_PROJECT": "p", "K_SERVICE": "backend", "RATE_LIMIT_STORE": "memory"}, RateMemory},
		{"firestore", merge(vertexEnv(), map[string]string{"RATE_LIMIT_STORE": "Firestore"}), RateFirestore},
		{"memory", merge(vertexEnv(), map[string]string{"RATE_LIMIT_STORE": "memory"}), RateMemory},
		{"firestore needs a project", map[string]string{"LLM_PROVIDER": "fake", "RATE_LIMIT_STORE": "firestore"}, ""},
		{"unknown", merge(vertexEnv(), map[string]string{"RATE_LIMIT_STORE": "redis"}), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := FromEnv(getenv(tt.env))
			switch {
			case tt.want == "" && (err == nil || !strings.Contains(err.Error(), "RATE_LIMIT_STORE")):
				t.Errorf("error %v, want one naming RATE_LIMIT_STORE", err)
			case tt.want != "" && (err != nil || c.RateLimitStore != tt.want):
				t.Errorf("store = %q %v, want %q", c.RateLimitStore, err, tt.want)
			case tt.want != "" && c.RateLimitStoreDefaulted != (tt.env["RATE_LIMIT_STORE"] == "" && tt.want == RateFirestore):
				t.Errorf("defaulted = %t for %v", c.RateLimitStoreDefaulted, tt.env)
			}
		})
	}
}

func TestStreamPredictConfig(t *testing.T) {
	tests := []struct {
		value string
		on    bool
		want  string // fragment of the error; empty means valid
	}{
		{"", false, ""},
		{"off", false, ""},
		{"on", true, ""},
		{"ON", true, ""},
		{"true", true, ""},
		{"0", false, ""},
		{"stream", false, `STREAM_PREDICT must be on or off, got "stream"`},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			env := vertexEnv()
			if tt.value != "" {
				env["STREAM_PREDICT"] = tt.value
			}
			c, err := FromEnv(getenv(env))
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("error %v, want it to contain %q", err, tt.want)
			case tt.want == "" && c.StreamPredictOn() != tt.on:
				t.Errorf("StreamPredictOn = %v, want %v", c.StreamPredictOn(), tt.on)
			}
		})
	}
	if err := (Config{LLMProvider: ProviderFake, StreamPredict: "maybe"}).validate(); err == nil || !strings.Contains(err.Error(), "STREAM_PREDICT") {
		t.Errorf("validate accepted STREAM_PREDICT=maybe: %v", err)
	}
}

func TestTextileConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.TextileEngine || c.TextileFastPath != 0 || c.TextileRulings != "data/textile_rulings.json" {
		t.Fatalf("textile defaults = %v %v %q %v", c.TextileEngine, c.TextileFastPath, c.TextileRulings, err)
	}
	on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"TEXTILE_ENGINE": "on", "TEXTILE_FAST_PATH": "0.95"})))
	if err != nil || !on.TextileEngine || on.TextileFastPath != 0.95 {
		t.Errorf("textile on = %+v %v", on.TextileEngine, err)
	}
	if on.TextilePrompt != "v1" {
		t.Errorf("textile prompt default = %q", on.TextilePrompt)
	}
	for _, bad := range []map[string]string{{"TEXTILE_ENGINE": "maybe"}, {"TEXTILE_FAST_PATH": "1.5"}, {"TEXTILE_PROMPT": "v3"}} {
		if _, err := FromEnv(getenv(merge(vertexEnv(), bad))); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestUSMCAConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.USMCAEngine || c.USMCAFastPath != 0 || c.USMCALabels != "data/labels_usmca.jsonl" {
		t.Fatalf("usmca defaults = %v %v %q %v", c.USMCAEngine, c.USMCAFastPath, c.USMCALabels, err)
	}
	on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"USMCA_ENGINE": "on", "USMCA_FAST_PATH": "0.9"})))
	if err != nil || !on.USMCAEngine || on.USMCAFastPath != 0.9 {
		t.Errorf("usmca on = %v %v %v", on.USMCAEngine, on.USMCAFastPath, err)
	}
	for _, bad := range []map[string]string{{"USMCA_ENGINE": "maybe"}, {"USMCA_FAST_PATH": "1.5"}, {"USMCA_FAST_PATH": "-0.1"}} {
		if _, err := FromEnv(getenv(merge(vertexEnv(), bad))); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestPharmaConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.PharmaEngine || c.PharmaFastPath != 0 || c.PharmaRulings != "data/pharma_rulings.json" {
		t.Fatalf("pharma defaults = %v %v %q %v", c.PharmaEngine, c.PharmaFastPath, c.PharmaRulings, err)
	}
	tests := []struct {
		env    map[string]string
		on     bool
		fast   float64
		wantOK bool
	}{
		{map[string]string{"PHARMA_ENGINE": "on"}, true, 0, true},
		{map[string]string{"PHARMA_ENGINE": "ON", "PHARMA_FAST_PATH": "0.97"}, true, 0.97, true},
		{map[string]string{"PHARMA_ENGINE": "off", "PHARMA_FAST_PATH": "1"}, false, 1, true},
		{map[string]string{"PHARMA_ENGINE": "maybe"}, false, 0, false},
		{map[string]string{"PHARMA_FAST_PATH": "1.5"}, false, 0, false},
		{map[string]string{"PHARMA_FAST_PATH": "-0.1"}, false, 0, false},
		{map[string]string{"PHARMA_FAST_PATH": "high"}, false, 0, false},
	}
	for _, tt := range tests {
		got, err := FromEnv(getenv(merge(vertexEnv(), tt.env)))
		if (err == nil) != tt.wantOK {
			t.Errorf("%v: err = %v, want ok %v", tt.env, err, tt.wantOK)
			continue
		}
		if tt.wantOK && (got.PharmaEngine != tt.on || got.PharmaFastPath != tt.fast) {
			t.Errorf("%v = engine %v fast %v", tt.env, got.PharmaEngine, got.PharmaFastPath)
		}
	}
}

func TestFastPathByFamily(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.FastPathByFamily != "off" || c.FamilyBars() {
		t.Fatalf("default = %q %v %v", c.FastPathByFamily, c.FamilyBars(), err)
	}
	for _, tt := range []struct {
		v    string
		want bool
		bad  bool
	}{{"on", true, false}, {"ON", true, false}, {"off", false, false}, {"true", false, true}, {"family", false, true}} {
		c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"FAST_PATH_BY_FAMILY": tt.v})))
		switch {
		case tt.bad && (err == nil || !strings.Contains(err.Error(), "FAST_PATH_BY_FAMILY must be on or off")):
			t.Errorf("%q accepted: %v", tt.v, err)
		case !tt.bad && (err != nil || c.FamilyBars() != tt.want):
			t.Errorf("%q = %v %v, want %v", tt.v, c.FamilyBars(), err, tt.want)
		}
	}
}

func TestPartsHTSSuggestIsOnByDefault(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || !c.PartsHTSSuggest || c.PartsHTSSuggestSet || c.PartHTSIndex != "data/part_hts_index.json" {
		t.Fatalf("parts hts defaults = %v %v %q %v", c.PartsHTSSuggest, c.PartsHTSSuggestSet, c.PartHTSIndex, err)
	}
	off, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"PARTS_HTS_SUGGEST": "off"})))
	if err != nil || off.PartsHTSSuggest || !off.PartsHTSSuggestSet {
		t.Errorf("parts hts off = %v %v %v", off.PartsHTSSuggest, off.PartsHTSSuggestSet, err)
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"PARTS_HTS_SUGGEST": "maybe"}))); err == nil || !strings.Contains(err.Error(), "PARTS_HTS_SUGGEST must be on or off") {
		t.Errorf("bad value = %v", err)
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"PART_HTS_INDEX": "data/facts"}))); err == nil || !strings.Contains(err.Error(), "PART_HTS_INDEX must be a .json file") {
		t.Errorf("bad index = %v", err)
	}
}

func TestHTSSuggestConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.HTSSuggest || c.HTSIndex != "data/hts_index.json" {
		t.Fatalf("hts defaults = %v %q %v", c.HTSSuggest, c.HTSIndex, err)
	}
	on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"HTS_SUGGEST": "ON", "HTS_INDEX": "/data/x.json"})))
	if err != nil || !on.HTSSuggest || on.HTSIndex != "/data/x.json" {
		t.Errorf("hts on = %v %q %v", on.HTSSuggest, on.HTSIndex, err)
	}
	tests := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"HTS_SUGGEST": "maybe"}, "HTS_SUGGEST must be on or off"},
		{map[string]string{"HTS_SUGGEST": "on", "HTS_INDEX": "data/facts"}, "HTS_INDEX must be a .json file"},
	}
	for _, tt := range tests {
		if _, err := FromEnv(getenv(merge(vertexEnv(), tt.env))); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: error %v, want %q", tt.env, err, tt.want)
		}
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"HTS_INDEX": "data/facts"}))); err != nil {
		t.Errorf("HTS_INDEX is not checked while off: %v", err)
	}
}

func TestDutyLiveMFNConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.DutyLiveMFN || c.DutyLiveMFNTTL != 24*time.Hour || c.DutyLiveMFNTimeout != 5*time.Second {
		t.Fatalf("live MFN defaults = %v %s %s %v", c.DutyLiveMFN, c.DutyLiveMFNTTL, c.DutyLiveMFNTimeout, err)
	}
	on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"DUTY_LIVE_MFN": "on", "DUTY_LIVE_MFN_TTL": "6h", "DUTY_LIVE_MFN_TIMEOUT": "3s"})))
	if err != nil || !on.DutyLiveMFN || on.DutyLiveMFNTTL != 6*time.Hour || on.DutyLiveMFNTimeout != 3*time.Second {
		t.Errorf("live MFN on = %v %s %s %v", on.DutyLiveMFN, on.DutyLiveMFNTTL, on.DutyLiveMFNTimeout, err)
	}
	for _, bad := range []map[string]string{{"DUTY_LIVE_MFN": "yes please"}, {"DUTY_LIVE_MFN_TTL": "0s"}, {"DUTY_LIVE_MFN_TTL": "soon"},
		{"DUTY_LIVE_MFN_TIMEOUT": "-1s"}, {"DUTY_LIVE_MFN_TIMEOUT": "2m"}} {
		if _, err := FromEnv(getenv(merge(vertexEnv(), bad))); err == nil || !strings.Contains(err.Error(), "DUTY_LIVE_MFN") {
			t.Errorf("%v accepted: %v", bad, err)
		}
	}
}

func TestNearMissAdviceConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.NearMissAdvice {
		t.Fatalf("NEAR_MISS_ADVICE default = %v %v, want off", c.NearMissAdvice, err)
	}
	for v, want := range map[string]bool{"on": true, "ON": true, "1": true, "off": false, "0": false} {
		c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"NEAR_MISS_ADVICE": v})))
		if err != nil || c.NearMissAdvice != want {
			t.Errorf("NEAR_MISS_ADVICE=%s = %v %v, want %v", v, c.NearMissAdvice, err, want)
		}
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"NEAR_MISS_ADVICE": "maybe"}))); err == nil || !strings.Contains(err.Error(), "NEAR_MISS_ADVICE") {
		t.Errorf("NEAR_MISS_ADVICE=maybe: %v", err)
	}
}

func TestFollowAdviceAndMaxMovesConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.FollowAdvice || c.PlanMaxMoves != 12 {
		t.Fatalf("defaults: FOLLOW_ADVICE %v, PLAN_MAX_MOVES %d, %v", c.FollowAdvice, c.PlanMaxMoves, err)
	}
	c, err = FromEnv(getenv(merge(vertexEnv(), map[string]string{"FOLLOW_ADVICE": "on", "NEAR_MISS_ADVICE": "on", "PLAN_MAX_MOVES": "20"})))
	if err != nil || !c.FollowAdvice || c.PlanMaxMoves != 20 {
		t.Errorf("on: %v %d %v", c.FollowAdvice, c.PlanMaxMoves, err)
	}
	for env, want := range map[string]map[string]string{
		"needs NEAR_MISS_ADVICE": {"FOLLOW_ADVICE": "on"},
		"FOLLOW_ADVICE must be":  {"FOLLOW_ADVICE": "maybe", "NEAR_MISS_ADVICE": "on"},
		"PLAN_MAX_MOVES":         {"PLAN_MAX_MOVES": "0"},
	} {
		if _, err := FromEnv(getenv(merge(vertexEnv(), want))); err == nil || !strings.Contains(err.Error(), env) {
			t.Errorf("%v: %v, want an error naming %q", want, err, env)
		}
	}
}

func TestATIGACheckConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.ATIGACheck {
		t.Fatalf("ATIGA_CHECK default = %v %v, want off", c.ATIGACheck, err)
	}
	for v, want := range map[string]bool{"on": true, "ON": true, "1": true, "off": false, "0": false} {
		c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"ATIGA_CHECK": v})))
		if err != nil || c.ATIGACheck != want {
			t.Errorf("ATIGA_CHECK=%s = %v %v, want %v", v, c.ATIGACheck, err, want)
		}
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"ATIGA_CHECK": "maybe"}))); err == nil || !strings.Contains(err.Error(), "ATIGA_CHECK") {
		t.Errorf("ATIGA_CHECK=maybe: %v", err)
	}
}

func TestADCVDCheckConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.ADCVDCheck {
		t.Fatalf("ADCVD_CHECK default = %v %v, want off", c.ADCVDCheck, err)
	}
	for v, want := range map[string]bool{"on": true, "ON": true, "1": true, "off": false, "0": false} {
		c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"ADCVD_CHECK": v})))
		if err != nil || c.ADCVDCheck != want {
			t.Errorf("ADCVD_CHECK=%s = %v %v, want %v", v, c.ADCVDCheck, err, want)
		}
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"ADCVD_CHECK": "maybe"}))); err == nil || !strings.Contains(err.Error(), "ADCVD_CHECK") {
		t.Errorf("ADCVD_CHECK=maybe: %v", err)
	}
}

func TestADCVDScopeReaderConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.ADCVDScopeReader || c.ADCVDReaderModel != "gemini-4-argon" {
		t.Fatalf("defaults = %v %q %v, want off and gemini-4-argon", c.ADCVDScopeReader, c.ADCVDReaderModel, err)
	}
	c, err = FromEnv(getenv(merge(vertexEnv(), map[string]string{"ADCVD_CHECK": "on", "ADCVD_SCOPE_READER": "on"})))
	if err != nil || !c.ADCVDScopeReader {
		t.Errorf("ADCVD_SCOPE_READER=on with the check on = %v %v", c.ADCVDScopeReader, err)
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"ADCVD_SCOPE_READER": "on"}))); err == nil || !strings.Contains(err.Error(), "ADCVD_CHECK=on") {
		t.Errorf("reader without the check: %v", err)
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"ADCVD_SCOPE_READER": "maybe"}))); err == nil || !strings.Contains(err.Error(), "ADCVD_SCOPE_READER") {
		t.Errorf("ADCVD_SCOPE_READER=maybe: %v", err)
	}
}

func TestExportCFR177Config(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.ExportCFR177 {
		t.Fatalf("EXPORT_CFR177 default = %v %v, want off", c.ExportCFR177, err)
	}
	for v, want := range map[string]bool{"on": true, "ON": true, "1": true, "off": false, "0": false} {
		c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"EXPORT_CFR177": v})))
		if err != nil || c.ExportCFR177 != want {
			t.Errorf("EXPORT_CFR177=%s = %v %v, want %v", v, c.ExportCFR177, err, want)
		}
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"EXPORT_CFR177": "maybe"}))); err == nil || !strings.Contains(err.Error(), "EXPORT_CFR177") {
		t.Errorf("EXPORT_CFR177=maybe: %v", err)
	}
}

func TestBOMVersionsConfig(t *testing.T) {
	for _, tt := range []struct {
		value, want string
		ok          bool
	}{
		{"", "off", true}, {"off", "off", true}, {"ON", "on", true}, {"true", "", false}, {"maybe", "", false},
	} {
		c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"BOM_VERSIONS": tt.value})))
		switch {
		case tt.ok && (err != nil || c.BOMVersions != tt.want):
			t.Errorf("BOM_VERSIONS=%q: got %q, %v; want %q", tt.value, c.BOMVersions, err, tt.want)
		case !tt.ok && (err == nil || !strings.Contains(err.Error(), "BOM_VERSIONS must be on or off")):
			t.Errorf("BOM_VERSIONS=%q accepted: %v", tt.value, err)
		}
	}
}

func TestBrokerWorkflowFlag(t *testing.T) {
	for _, tt := range []struct {
		value, want string
		ok          bool
	}{
		{"", "off", true}, {"off", "off", true}, {"ON", "on", true}, {"yes", "", false},
	} {
		c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"BROKER_WORKFLOW": tt.value})))
		switch {
		case tt.ok && (err != nil || c.BrokerWorkflow != tt.want):
			t.Errorf("BROKER_WORKFLOW=%q: got %q, %v; want %q", tt.value, c.BrokerWorkflow, err, tt.want)
		case !tt.ok && (err == nil || !strings.Contains(err.Error(), "BROKER_WORKFLOW must be on or off")):
			t.Errorf("BROKER_WORKFLOW=%q accepted: %v", tt.value, err)
		}
	}
}

func TestTeamsConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.Teams || c.TeamsAudience != "" {
		t.Fatalf("teams defaults = %v %q %v", c.Teams, c.TeamsAudience, err)
	}
	const aud = "1234-abc.apps.googleusercontent.com"
	on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"TEAMS": "on", "TEAMS_AUDIENCE": aud})))
	if err != nil || !on.Teams || on.TeamsAudience != aud {
		t.Errorf("teams on = %v %q %v", on.Teams, on.TeamsAudience, err)
	}
	// An audience alone does nothing: teams stays off.
	if off, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"TEAMS_AUDIENCE": aud}))); err != nil || off.Teams {
		t.Errorf("audience without TEAMS = %v %v", off.Teams, err)
	}
	for _, bad := range []map[string]string{
		{"TEAMS": "maybe", "TEAMS_AUDIENCE": aud},
		{"TEAMS": "on"}, // no audience: any client's token would pass
		{"TEAMS": "on", "TEAMS_AUDIENCE": "my-backend-url"}, // not an OAuth client ID
	} {
		if _, err := FromEnv(getenv(merge(vertexEnv(), bad))); err == nil || !strings.Contains(err.Error(), "TEAMS") {
			t.Errorf("%v accepted: %v", bad, err)
		}
	}
}

func TestAPIKeysConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.APIKeys {
		t.Fatalf("API keys default = %v %v, want off", c.APIKeys, err)
	}
	tests := []struct {
		name string
		env  map[string]string
		on   bool
		want string // fragment of the error; empty means valid
	}{
		{"on with admin token", map[string]string{"API_KEYS": "on", "ADMIN_TOKEN": "local-admin"}, true, ""},
		{"off explicitly", map[string]string{"API_KEYS": "off"}, false, ""},
		{"bad value", map[string]string{"API_KEYS": "maybe"}, false, "API_KEYS must be on or off"},
		{"needs admin token", map[string]string{"API_KEYS": "on"}, false, "API_KEYS=on needs ADMIN_TOKEN"},
		{"Cloud Run needs firestore", map[string]string{"API_KEYS": "on", "ADMIN_TOKEN": "a-long-admin-token-123", "K_SERVICE": "backend", "CASES_STORE": "memory"}, false, "CASES_STORE=firestore"},
		{"Cloud Run with firestore", map[string]string{"API_KEYS": "on", "ADMIN_TOKEN": "a-long-admin-token-123", "K_SERVICE": "backend"}, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := FromEnv(getenv(merge(vertexEnv(), tt.env)))
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("error %v, want it to contain %q", err, tt.want)
			case tt.want == "" && c.APIKeys != tt.on:
				t.Errorf("APIKeys = %v, want %v", c.APIKeys, tt.on)
			}
		})
	}
}

func TestEvalSliceConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.EvalSlice || c.EvalSliceMaxDrop != 2 || c.EvalSliceBandMin != 0.95 {
		t.Fatalf("eval slice defaults = %v %d %v %v", c.EvalSlice, c.EvalSliceMaxDrop, c.EvalSliceBandMin, err)
	}
	on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"EVAL_SLICE": "ON", "EVAL_SLICE_MAX_DROP": "0", "EVAL_SLICE_BAND_MIN": "1"})))
	if err != nil || !on.EvalSlice || on.EvalSliceMaxDrop != 0 || on.EvalSliceBandMin != 1 {
		t.Errorf("eval slice on = %v %d %v %v", on.EvalSlice, on.EvalSliceMaxDrop, on.EvalSliceBandMin, err)
	}
	tests := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"EVAL_SLICE": "sometimes"}, "EVAL_SLICE must be on or off"},
		{map[string]string{"EVAL_SLICE_MAX_DROP": "-1"}, "EVAL_SLICE_MAX_DROP must be 0 or more"},
		{map[string]string{"EVAL_SLICE_MAX_DROP": "two"}, "not an integer"},
		{map[string]string{"EVAL_SLICE_BAND_MIN": "0"}, "EVAL_SLICE_BAND_MIN must be in (0, 1]"},
		{map[string]string{"EVAL_SLICE_BAND_MIN": "95"}, "EVAL_SLICE_BAND_MIN must be in (0, 1]"},
	}
	for _, tt := range tests {
		if _, err := FromEnv(getenv(merge(vertexEnv(), tt.env))); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: error %v, want %q", tt.env, err, tt.want)
		}
	}
}

func TestStrictAuthConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.StrictAuth {
		t.Fatalf("STRICT_AUTH default = %v %v, want off", c.StrictAuth, err)
	}
	for _, v := range []string{"on", "ON", "true", "1"} {
		if on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"STRICT_AUTH": v}))); err != nil || !on.StrictAuth {
			t.Errorf("STRICT_AUTH=%s = %v %v", v, on.StrictAuth, err)
		}
	}
	for _, v := range []string{"off", "false", "0", ""} {
		if off, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"STRICT_AUTH": v}))); err != nil || off.StrictAuth {
			t.Errorf("STRICT_AUTH=%q = %v %v", v, off.StrictAuth, err)
		}
	}
	for _, v := range []string{"maybe", "yes", "2"} {
		if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"STRICT_AUTH": v}))); err == nil || !strings.Contains(err.Error(), "STRICT_AUTH") {
			t.Errorf("STRICT_AUTH=%q accepted: %v", v, err)
		}
	}
	// It is independent of CASE_OWNERSHIP: neither turns the other on.
	both, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"STRICT_AUTH": "on"})))
	if err != nil || both.CaseOwnership {
		t.Errorf("STRICT_AUTH turned CASE_OWNERSHIP on: %v %v", both.CaseOwnership, err)
	}
}

const auditKey = "0123456789abcdef0123456789abcdef-secret" // 39 bytes

func TestAuditConfigDefaultsAndAutoPolicy(t *testing.T) {
	// No key, no AUDIT: off (auto never enables itself without the secret).
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.Audit || c.AuditRetentionDays != 90 || c.AuditActorKeyID != "1" || c.AuditMode != "auto" {
		t.Fatalf("defaults = audit %v days %d keyid %q mode %q err %v", c.Audit, c.AuditRetentionDays, c.AuditActorKeyID, c.AuditMode, err)
	}
	// Even on Cloud Run: no secret, no audit, no failure of an existing deployment.
	run := merge(vertexEnv(), map[string]string{"K_SERVICE": "svc"})
	if cr, err := FromEnv(getenv(run)); err != nil || cr.Audit {
		t.Errorf("Cloud Run without a key: audit=%v err=%v, want off and no error", cr.Audit, err)
	}
	// auto + key: on.
	if on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"AUDIT_ACTOR_KEY": auditKey}))); err != nil || !on.Audit {
		t.Errorf("auto with a key: audit=%v err=%v", on.Audit, err)
	}
	// off wins over a key.
	if off, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"AUDIT": "off", "AUDIT_ACTOR_KEY": auditKey}))); err != nil || off.Audit {
		t.Errorf("AUDIT=off with a key: audit=%v err=%v", off.Audit, err)
	}
	for _, v := range []string{"on", "true", "1"} {
		if on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"AUDIT": v, "AUDIT_ACTOR_KEY": auditKey}))); err != nil || !on.Audit {
			t.Errorf("AUDIT=%s: %v %v", v, on.Audit, err)
		}
	}
}

func TestAuditConfigRefusesUnsafeSettings(t *testing.T) {
	tests := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"AUDIT": "on"}, "AUDIT_ACTOR_KEY"},                             // on without the secret fails startup
		{map[string]string{"AUDIT": "on", "AUDIT_ACTOR_KEY": "short"}, "AUDIT_ACTOR_KEY"}, // weak key
		{map[string]string{"AUDIT_ACTOR_KEY": "short"}, "AUDIT_ACTOR_KEY"},                // a key was given but is too short: no silent off
		{map[string]string{"AUDIT": "maybe"}, "AUDIT must be"},
		{map[string]string{"AUDIT_ACTOR_KEY": auditKey, "AUDIT_ACTOR_KEY_ID": "Key 1"}, "AUDIT_ACTOR_KEY_ID"},
		{map[string]string{"AUDIT_RETENTION_DAYS": "0"}, "AUDIT_RETENTION_DAYS"},
		{map[string]string{"AUDIT_RETENTION_DAYS": "-5"}, "AUDIT_RETENTION_DAYS"},
		{map[string]string{"AUDIT_RETENTION_DAYS": "3651"}, "AUDIT_RETENTION_DAYS"},
		{map[string]string{"AUDIT_RETENTION_DAYS": "ninety"}, "AUDIT_RETENTION_DAYS"},
		{map[string]string{"AUDIT_STORE": "s3"}, "AUDIT_STORE"},
	}
	for _, tt := range tests {
		if _, err := FromEnv(getenv(merge(vertexEnv(), tt.env))); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: error %v, want %q", tt.env, err, tt.want)
		}
	}
	// The error never prints the key.
	_, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"AUDIT": "on", "AUDIT_ACTOR_KEY": "short-secret-xyz"})))
	if err == nil || strings.Contains(err.Error(), "short-secret-xyz") {
		t.Errorf("config error leaks the key: %v", err)
	}
}

func TestAuditConfigRetentionStoreAndSecretHandling(t *testing.T) {
	c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"AUDIT_ACTOR_KEY": auditKey, "AUDIT_RETENTION_DAYS": "30", "AUDIT_ACTOR_KEY_ID": "2"})))
	if err != nil || c.AuditRetentionDays != 30 || c.AuditActorKeyID != "2" {
		t.Fatalf("retention/keyid = %d %q %v", c.AuditRetentionDays, c.AuditActorKeyID, err)
	}
	if strings.Contains(c.String(), auditKey) {
		t.Error("Config.String leaks AUDIT_ACTOR_KEY")
	}
	// The store follows CASES_STORE unless set.
	for cases, want := range map[string]string{"memory": "memory", "file": "file"} {
		got, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"CASES_STORE": cases})))
		if err != nil || got.AuditStore != want {
			t.Errorf("CASES_STORE=%s -> AUDIT_STORE %q %v, want %q", cases, got.AuditStore, err, want)
		}
	}
	if fs, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"CASES_STORE": "firestore"}))); err != nil || fs.AuditStore != "firestore" {
		t.Errorf("firestore cases -> %q %v", fs.AuditStore, err)
	}
	if d, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"CASES_STORE": "file", "AUDIT_DIR": "off"}))); err != nil || d.AuditStore != "memory" {
		t.Errorf("AUDIT_DIR=off -> %q %v, want memory", d.AuditStore, err)
	}
	if f, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"AUDIT_STORE": "file"}))); err != nil || f.AuditDir != "../data/audit" {
		t.Errorf("file store dir = %q %v", f.AuditDir, err)
	}
}

func TestAPISecurityLimitsConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if c.RateBasicPerMin != 120 || c.RateMaxInFlight != 8 || c.RateAuthFailuresPerMin != 10 || c.DailySpendClientShare != 0.1 || c.RequireBearer {
		t.Fatalf("defaults basic=%d in_flight=%d auth_failures=%d share=%v bearer=%t", c.RateBasicPerMin, c.RateMaxInFlight, c.RateAuthFailuresPerMin, c.DailySpendClientShare, c.RequireBearer)
	}
	tests := []struct {
		env     map[string]string
		wantErr string
	}{
		{map[string]string{"RATE_BASIC_PER_MIN": "0", "RATE_MAX_IN_FLIGHT": "0", "DAILY_SPEND_CLIENT_SHARE": "0"}, ""},
		{map[string]string{"DAILY_SPEND_CLIENT_SHARE": "1"}, ""},
		{map[string]string{"REQUIRE_BEARER": "on"}, ""},
		{map[string]string{"RATE_BASIC_PER_MIN": "-1"}, "RATE_BASIC_PER_MIN"},
		{map[string]string{"RATE_MAX_IN_FLIGHT": "-2"}, "RATE_MAX_IN_FLIGHT"},
		{map[string]string{"RATE_AUTH_FAILURES_PER_MIN": "-1"}, "RATE_AUTH_FAILURES_PER_MIN"},
		{map[string]string{"DAILY_SPEND_CLIENT_SHARE": "1.5"}, "DAILY_SPEND_CLIENT_SHARE"},
		{map[string]string{"DAILY_SPEND_CLIENT_SHARE": "-0.1"}, "DAILY_SPEND_CLIENT_SHARE"},
		{map[string]string{"DAILY_SPEND_CLIENT_SHARE": "NaN"}, "DAILY_SPEND_CLIENT_SHARE"},
		{map[string]string{"REQUIRE_BEARER": "maybe"}, "REQUIRE_BEARER"},
	}
	for _, tt := range tests {
		_, err := FromEnv(getenv(merge(vertexEnv(), tt.env)))
		switch {
		case tt.wantErr == "" && err != nil:
			t.Errorf("%v: %v", tt.env, err)
		case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
			t.Errorf("%v: error %v, want one naming %s", tt.env, err, tt.wantErr)
		}
	}
}

// #420: a production-looking deployment must say which auth/audit switches
// are off instead of booting as though it were fully locked down.
func TestProductionWarnings(t *testing.T) {
	cloud := map[string]string{"K_SERVICE": "backend", "GOOGLE_CLOUD_PROJECT": "p"}
	c, err := FromEnv(getenv(cloud))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Warnings) != 3 {
		t.Fatalf("warnings = %q", c.Warnings)
	}
	for _, flag := range []string{"STRICT_AUTH", "REQUIRE_BEARER", "AUDIT_ACTOR_KEY"} {
		var found bool
		for _, w := range c.Warnings {
			if strings.Contains(w, flag) {
				found = true
			}
		}
		if !found {
			t.Errorf("no warning names %s: %q", flag, c.Warnings)
		}
	}

	locked := merge(cloud, map[string]string{
		"STRICT_AUTH":     "on",
		"REQUIRE_BEARER":  "on",
		"AUDIT_ACTOR_KEY": "0123456789abcdef0123456789abcdef0123456789abcdef",
	})
	if c, err := FromEnv(getenv(locked)); err != nil || len(c.Warnings) != 0 {
		t.Errorf("fully configured Cloud Run: warnings %q, err %v", c.Warnings, err)
	}
	if c, err := FromEnv(getenv(vertexEnv())); err != nil || len(c.Warnings) != 0 {
		t.Errorf("local dev: warnings %q, err %v", c.Warnings, err)
	}
}

// #421: the proxy trust list is explicit and a bad range is a startup error,
// so a typo cannot silently let any caller choose its rate bucket.
func TestTrustedProxyCIDRs(t *testing.T) {
	c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"TRUSTED_PROXY_CIDRS": "10.0.0.0/8, 2001:db8::/32"})))
	if err != nil || len(c.TrustedProxyCIDRs) != 2 {
		t.Fatalf("cidrs = %d, err = %v", len(c.TrustedProxyCIDRs), err)
	}
	if c, err := FromEnv(getenv(vertexEnv())); err != nil || len(c.TrustedProxyCIDRs) != 0 {
		t.Fatalf("default cidrs = %d, err = %v", len(c.TrustedProxyCIDRs), err)
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"TRUSTED_PROXY_CIDRS": "10.0.0.0/33"}))); err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXY_CIDRS") {
		t.Errorf("bad cidr: %v", err)
	}
}

func TestJapanEngineGateConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || !c.JapanEngine {
		t.Fatalf("JAPAN_ENGINE default = %v, %v; want on", c.JapanEngine, err)
	}
	for _, v := range []string{"off", "false", "0"} {
		off, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"JAPAN_ENGINE": v})))
		if err != nil || off.JapanEngine {
			t.Errorf("JAPAN_ENGINE=%s = %v, %v; want off", v, off.JapanEngine, err)
		}
	}
	for _, v := range []string{"on", "true", "1"} {
		on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"JAPAN_ENGINE": v})))
		if err != nil || !on.JapanEngine {
			t.Errorf("JAPAN_ENGINE=%s = %v, %v", v, on.JapanEngine, err)
		}
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"JAPAN_ENGINE": "maybe"}))); err == nil || !strings.Contains(err.Error(), "JAPAN_ENGINE") {
		t.Errorf("bad JAPAN_ENGINE error = %v", err)
	}
}

func TestUSMCARulesExt(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.USMCARulesExt {
		t.Fatalf("USMCA_RULES_EXT default = %v, %v; want off", c.USMCARulesExt, err)
	}
	on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"USMCA_RULES_EXT": "on"})))
	if err != nil || !on.USMCARulesExt {
		t.Fatalf("USMCA_RULES_EXT=on = %v, %v", on.USMCARulesExt, err)
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"USMCA_RULES_EXT": "maybe"}))); err == nil {
		t.Fatal("USMCA_RULES_EXT=maybe accepted")
	}
}

func TestRecordsFlagsDefaultOff(t *testing.T) {
	base := map[string]string{"LLM_PROVIDER": "fake"}
	get := func(extra map[string]string) func(string) string {
		return func(k string) string {
			if v, ok := extra[k]; ok {
				return v
			}
			return base[k]
		}
	}
	c, err := FromEnv(get(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.AuditExport || c.Retention || c.CachePurge {
		t.Fatalf("records flags on by default: export=%v retention=%v cache purge=%v", c.AuditExport, c.Retention, c.CachePurge)
	}
	c, err = FromEnv(get(map[string]string{"AUDIT_EXPORT": "on", "RETENTION": "on", "CACHE_PURGE": "on"}))
	if err != nil || !c.AuditExport || !c.Retention || !c.CachePurge {
		t.Fatalf("on: %+v %v", c.AuditExport, err)
	}
	if _, err := FromEnv(get(map[string]string{"CACHE_PURGE": "maybe"})); err == nil {
		t.Fatal("accepted CACHE_PURGE=maybe")
	}
	if _, err := FromEnv(get(map[string]string{"RETENTION": "maybe"})); err == nil {
		t.Fatal("accepted RETENTION=maybe")
	}
}

func TestSSOAndSCIMConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.SSO || c.SCIM {
		t.Fatalf("defaults = %v %v %v, want both off", c.SSO, c.SCIM, err)
	}
	teams := map[string]string{"TEAMS": "on", "TEAMS_AUDIENCE": "1234-abc.apps.googleusercontent.com"}
	sso := merge(teams, map[string]string{"SSO": "on", "SSO_SESSION_KEY": strings.Repeat("k", 32), "SSO_SITE_URL": "https://app.example.com"})
	on, err := FromEnv(getenv(merge(vertexEnv(), merge(sso, map[string]string{"SCIM": "on"}))))
	if ac, err := FromEnv(getenv(merge(vertexEnv(), merge(teams, map[string]string{"ADMIN_CONSOLE": "on"})))); err != nil || !ac.AdminConsole {
		t.Errorf("admin console = %v %v", ac.AdminConsole, err)
	}
	if err != nil || !on.SSO || !on.SCIM || on.SSOSessionTTL != 8*time.Hour {
		t.Fatalf("on = %v %v %v %v", on.SSO, on.SCIM, on.SSOSessionTTL, err)
	}
	if strings.Contains(on.String(), strings.Repeat("k", 32)) {
		t.Error("the session key is printed")
	}
	for _, bad := range []map[string]string{
		{"SSO": "on", "SSO_SESSION_KEY": strings.Repeat("k", 32), "SSO_SITE_URL": "https://app.example.com"}, // no TEAMS
		merge(sso, map[string]string{"SSO_SESSION_KEY": "short"}),
		merge(sso, map[string]string{"SSO_SITE_URL": "http://app.example.com"}),
		merge(sso, map[string]string{"SSO_SITE_URL": "https://app.example.com/path"}),
		merge(sso, map[string]string{"SSO_SESSION_TTL": "48h"}),
		merge(teams, map[string]string{"SCIM": "on"}), // no SSO
		merge(sso, map[string]string{"SCIM": "maybe"}),
		{"ADMIN_CONSOLE": "on"}, // no TEAMS
		merge(teams, map[string]string{"ADMIN_CONSOLE": "maybe"}),
	} {
		if _, err := FromEnv(getenv(merge(vertexEnv(), bad))); err == nil || !strings.Contains(err.Error(), "SSO") && !strings.Contains(err.Error(), "SCIM") && !strings.Contains(err.Error(), "ADMIN_CONSOLE") {
			t.Errorf("%v accepted: %v", bad, err)
		}
	}
}

func TestWebhooksConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.Webhooks {
		t.Fatalf("default = %v %v, want off", c.Webhooks, err)
	}
	teams := map[string]string{"TEAMS": "on", "TEAMS_AUDIENCE": "1234-abc.apps.googleusercontent.com"}
	key := strings.Repeat("w", 32)
	on, err := FromEnv(getenv(merge(vertexEnv(), merge(teams, map[string]string{"WEBHOOKS": "on", "WEBHOOKS_SECRET_KEY": key}))))
	if err != nil || !on.Webhooks || on.WebhooksSecretKey != key {
		t.Fatalf("on = %v %v", on.Webhooks, err)
	}
	if strings.Contains(on.String(), key) {
		t.Error("the secret key is in the startup log line")
	}
	for _, bad := range []map[string]string{
		{"WEBHOOKS": "on", "WEBHOOKS_SECRET_KEY": key},
		merge(teams, map[string]string{"WEBHOOKS": "maybe", "WEBHOOKS_SECRET_KEY": key}),
		merge(teams, map[string]string{"WEBHOOKS": "on"}),
		merge(teams, map[string]string{"WEBHOOKS": "on", "WEBHOOKS_SECRET_KEY": "short-secret-value"}),
	} {
		if _, err := FromEnv(getenv(merge(vertexEnv(), bad))); err == nil || !strings.Contains(err.Error(), "WEBHOOKS") {
			t.Errorf("%v accepted: %v", bad, err)
		} else if strings.Contains(err.Error(), "short-secret-value") {
			t.Errorf("error repeats the key: %v", err)
		}
	}
}

func TestSupplierDeclarationsConfig(t *testing.T) {
	teams := map[string]string{"TEAMS": "on", "TEAMS_AUDIENCE": "1234-abc.apps.googleusercontent.com"}
	if c, err := FromEnv(getenv(vertexEnv())); err != nil || c.SupplierDeclarations || c.RateDeclarationPerMin != 30 {
		t.Errorf("default = %v %d %v, want off and 30 a minute", c.SupplierDeclarations, c.RateDeclarationPerMin, err)
	}
	if c, err := FromEnv(getenv(merge(vertexEnv(), merge(teams, map[string]string{"SUPPLIER_DECLARATIONS": "on", "RATE_DECLARATION_PER_MIN": "5"})))); err != nil || !c.SupplierDeclarations || c.RateDeclarationPerMin != 5 {
		t.Errorf("on = %v %d %v", c.SupplierDeclarations, c.RateDeclarationPerMin, err)
	}
	for _, bad := range []map[string]string{
		{"SUPPLIER_DECLARATIONS": "on"}, // no TEAMS
		merge(teams, map[string]string{"SUPPLIER_DECLARATIONS": "maybe"}),
		merge(teams, map[string]string{"SUPPLIER_DECLARATIONS": "on", "RATE_DECLARATION_PER_MIN": "-1"}),
	} {
		if _, err := FromEnv(getenv(merge(vertexEnv(), bad))); err == nil || !strings.Contains(err.Error(), "SUPPLIER_DECLARATIONS") && !strings.Contains(err.Error(), "RATE_DECLARATION_PER_MIN") {
			t.Errorf("%v accepted: %v", bad, err)
		}
	}
}

func TestTariffWatchConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.TariffWatch {
		t.Fatalf("default = %v %v, want off", c.TariffWatch, err)
	}
	for _, v := range []string{"on", "true", "1"} {
		if c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"TARIFF_WATCH": v}))); err != nil || !c.TariffWatch {
			t.Errorf("TARIFF_WATCH=%s = %v %v", v, c.TariffWatch, err)
		}
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"TARIFF_WATCH": "maybe"}))); err == nil || !strings.Contains(err.Error(), "TARIFF_WATCH") {
		t.Errorf("bad value = %v", err)
	}
}

func TestAKFTAACFTACheckConfig(t *testing.T) {
	for _, name := range []string{"AKFTA_CHECK", "ACFTA_CHECK"} {
		get := func(c Config) bool {
			if name == "AKFTA_CHECK" {
				return c.AKFTACheck
			}
			return c.ACFTACheck
		}
		c, err := FromEnv(getenv(vertexEnv()))
		if err != nil || get(c) {
			t.Fatalf("%s default = %v %v, want off", name, get(c), err)
		}
		for v, want := range map[string]bool{"on": true, "ON": true, "1": true, "off": false, "0": false} {
			c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{name: v})))
			if err != nil || get(c) != want {
				t.Errorf("%s=%s = %v %v, want %v", name, v, get(c), err, want)
			}
		}
		if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{name: "maybe"}))); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=maybe: %v", name, err)
		}
	}
}

func TestTextileRulesConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.TextileRules {
		t.Fatalf("TEXTILE_RULES default = %v %v, want off", c.TextileRules, err)
	}
	for v, want := range map[string]bool{"on": true, "ON": true, "1": true, "off": false, "0": false} {
		c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"TEXTILE_RULES": v})))
		if err != nil || c.TextileRules != want {
			t.Errorf("TEXTILE_RULES=%s = %v %v, want %v", v, c.TextileRules, err, want)
		}
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"TEXTILE_RULES": "maybe"}))); err == nil || !strings.Contains(err.Error(), "TEXTILE_RULES") {
		t.Errorf("TEXTILE_RULES=maybe: %v", err)
	}
}

func TestEvalDriftAlertsConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.EvalDriftAlerts {
		t.Fatalf("default = %v %v, want off", c.EvalDriftAlerts, err)
	}
	for _, v := range []string{"on", "true", "1"} {
		if c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"EVAL_DRIFT_ALERTS": v}))); err != nil || !c.EvalDriftAlerts {
			t.Errorf("EVAL_DRIFT_ALERTS=%s = %v %v", v, c.EvalDriftAlerts, err)
		}
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"EVAL_DRIFT_ALERTS": "maybe"}))); err == nil || !strings.Contains(err.Error(), "EVAL_DRIFT_ALERTS") {
		t.Errorf("bad value = %v", err)
	}
}

func TestVerifierPrefetchConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil || c.VerifierPrefetch != "off" {
		t.Fatalf("default = %q %v", c.VerifierPrefetch, err)
	}
	on, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"VERIFIER_PREFETCH": "on"})))
	if err != nil || on.VerifierPrefetch != "on" {
		t.Fatalf("on = %q %v", on.VerifierPrefetch, err)
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"VERIFIER_PREFETCH": "maybe"}))); err == nil || !strings.Contains(err.Error(), "VERIFIER_PREFETCH") {
		t.Fatalf("bad value accepted: %v", err)
	}
}

func TestVerifierModelConfig(t *testing.T) {
	c, err := FromEnv(getenv(vertexEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if c.VerifierTimeout != 60*time.Second || c.VerifierMaxRetries != 1 || c.FallbackVerifierModel != "gemini-3.8-flash" || c.VerifierHedgeAfter != 0 {
		t.Errorf("defaults = %s %d %q %s", c.VerifierTimeout, c.VerifierMaxRetries, c.FallbackVerifierModel, c.VerifierHedgeAfter)
	}
	set := merge(vertexEnv(), map[string]string{"VERIFIER_TIMEOUT": "15s", "VERIFIER_MAX_RETRIES": "0", "FALLBACK_VERIFIER_MODEL": "gemini-4-neon", "VERIFIER_HEDGE_AFTER": "12s"})
	if s, err := FromEnv(getenv(set)); err != nil || s.VerifierTimeout != 15*time.Second || s.VerifierMaxRetries != 0 || s.FallbackVerifierModel != "gemini-4-neon" || s.VerifierHedgeAfter != 12*time.Second {
		t.Errorf("set = %+v err %v", s, err)
	}
	if s, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"FALLBACK_VERIFIER_MODEL": "off"}))); err != nil || s.FallbackVerifierModel != "" {
		t.Errorf("off = %q err %v", s.FallbackVerifierModel, err)
	}
	if s, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"FALLBACK_ENGINE_MODEL": "off"}))); err != nil || s.FallbackVerifierModel != "" {
		t.Errorf("follows engine fallback off = %q err %v", s.FallbackVerifierModel, err)
	}
	for k, v := range map[string]string{"VERIFIER_TIMEOUT": "0s", "VERIFIER_MAX_RETRIES": "-1", "VERIFIER_HEDGE_AFTER": "-1s"} {
		if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{k: v}))); err == nil {
			t.Errorf("%s=%s accepted", k, v)
		}
	}
}

func TestRouterThinking(t *testing.T) {
	if c, err := FromEnv(getenv(vertexEnv())); err != nil || c.RouterThinking != "" {
		t.Errorf("default ROUTER_THINKING = %q %v, want empty", c.RouterThinking, err)
	}
	for _, v := range []string{"low", "minimal", "512"} {
		if c, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"ROUTER_THINKING": v}))); err != nil || c.RouterThinking != v {
			t.Errorf("ROUTER_THINKING=%s: %q %v", v, c.RouterThinking, err)
		}
	}
	if _, err := FromEnv(getenv(merge(vertexEnv(), map[string]string{"ROUTER_THINKING": "fast"}))); err == nil {
		t.Error("bad ROUTER_THINKING accepted")
	}
}
