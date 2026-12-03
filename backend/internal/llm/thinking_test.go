package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestParseThinking(t *testing.T) {
	for in, ok := range map[string]bool{"": true, "low": true, "MINIMAL": true, "high": true, "0": true, "512": true, "fast": false, "-1": false} {
		if _, err := ParseThinking(in); (err == nil) != ok {
			t.Errorf("ParseThinking(%q) err=%v, want ok=%v", in, err, ok)
		}
	}
}

// The thinking config reaches the Vertex request only for the router model.
func TestWithThinkingOnlyForRouterModel(t *testing.T) {
	var bodies []string
	v := newTestVertex(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`))
	})
	m := WithThinking(v, "router-flash", "low")
	for _, model := range []string{"router-flash", "engine-argon"} {
		if _, err := m.Generate(context.Background(), Request{Model: model, Messages: []Message{{Role: RoleUser, Content: "hi"}}}); err != nil {
			t.Fatal(err)
		}
	}
	if len(bodies) != 2 {
		t.Fatalf("got %d requests", len(bodies))
	}
	var cfg struct {
		GenerationConfig struct {
			ThinkingConfig *struct {
				ThinkingLevel string `json:"thinkingLevel"`
			} `json:"thinkingConfig"`
		} `json:"generationConfig"`
	}
	if err := json.Unmarshal([]byte(bodies[0]), &cfg); err != nil {
		t.Fatal(err)
	}
	if tc := cfg.GenerationConfig.ThinkingConfig; tc == nil || tc.ThinkingLevel != "LOW" {
		t.Errorf("router request has no LOW thinking level: %s", bodies[0])
	}
	if strings.Contains(bodies[1], "thinking") {
		t.Errorf("engine request carries a thinking config: %s", bodies[1])
	}
}

func TestVertexThinkingBudget(t *testing.T) {
	if tc := genaiThinking("256"); tc == nil || tc.ThinkingBudget == nil || *tc.ThinkingBudget != 256 || tc.ThinkingLevel != "" {
		t.Errorf("budget: %+v", tc)
	}
	if genaiThinking("") != nil {
		t.Error("empty thinking must leave the config unset")
	}
}

func TestWithThinkingEmptyIsUnwrapped(t *testing.T) {
	f := &Fake{}
	if WithThinking(f, "router-flash", "") != Model(f) {
		t.Error("empty thinking must return the model unchanged")
	}
}

func TestLiteLLMThinking(t *testing.T) {
	l := &LiteLLM{}
	for th, want := range map[string]string{"low": `"reasoning_effort":"low"`, "128": `"thinking":{"type":"enabled","budget_tokens":128}`} {
		b, err := l.RequestBody(Request{Model: "m", Thinking: th, Messages: []Message{{Role: RoleUser, Content: "x"}}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), want) {
			t.Errorf("thinking %q: body %s lacks %s", th, b, want)
		}
	}
	b, _ := l.RequestBody(Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "x"}}})
	if strings.Contains(string(b), "reasoning_effort") || strings.Contains(string(b), "thinking") {
		t.Errorf("default request carries thinking: %s", b)
	}
}

// The log line splits time spent waiting at the gate from the call itself.
func TestLoggingReportsGateWait(t *testing.T) {
	lg := debugLoggers(t)["allowlist"]
	gate := NewGate(1, time.Minute)
	mg := gate.model("gemini-4-argon")
	mg.overload()
	mg.next = time.Now().Add(150 * time.Millisecond)
	m := WithLogging(WithPace(&Fake{Respond: func(Request) (Response, error) { return Response{Text: "x", FinishReason: "STOP"}, nil }}, 10*time.Millisecond, gate), lg)
	if _, err := m.Generate(context.Background(), Request{Model: "gemini-4-argon"}); err != nil {
		t.Fatal(err)
	}
	var line struct {
		Wait *int64 `json:"wait_ms"`
	}
	out := bufs[lg].String()
	if err := json.Unmarshal([]byte(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0]), &line); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if line.Wait == nil || *line.Wait < 100 {
		t.Errorf("wait_ms not reported or too small: %s", out)
	}
}
