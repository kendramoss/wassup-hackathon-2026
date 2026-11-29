// Package promptsnap fingerprints every prompt the server sends to a model
// together with its version constant (D72; Prompts lists what is left out). snapshot.json holds a SHA-256 per prompt; the
// package test fails when a prompt's text changes while its version stays
// the same, so a prompt edit cannot ship under an old version name and every
// recorded result keeps meaning what its prompt_version says.
package promptsnap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/caseagent"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/clarify"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/domain"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/engine"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/extract"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/media"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/nearmiss"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/planner"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/router"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/tariffshift"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/verifier"
)

// Prompt is one model instruction and the version it is recorded under.
type Prompt struct {
	Name, Version, Text string
}

// fixturePrep stands in for the local OCR preparer: fixed text, so the
// rendered media prompt is reproducible without native tools.
type fixturePrep struct{}

func (fixturePrep) Prepare(context.Context, []media.Input) (media.Prepared, error) {
	return media.Prepared{Text: "=== FILE 1 PAGE 1 ===\nL1: Part | Country\nL2: Motor | China"}, nil
}

// Fixed inputs for the prompts that are rendered by code (user-message
// templates): a change to the template changes the rendered text.
var (
	fixtureFacts = "The widget's motor is made in China and its housing in Vietnam; final assembly is in Vietnam."
	fixtureDate  = time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
)

// Prompts returns every prompt the server sends to a model, with its JSON
// schema where it has one (a schema change changes the answer too).
//
// The extract call and the two ADK agents (verifier, case agent) are hashed
// as the first request they actually send, captured with a fake model:
// system instruction (for the agents, with the identity line ADK adds),
// user message, tool names, descriptions and argument schemas, and answer
// schema. An ADK upgrade that changes what the agents send therefore needs a
// version bump too.
//
// Left out on purpose: the eval-only prompts in cmd/eval (learnSystem and
// the torn-dev requester, which records requester-v1 itself), the health
// check ("Reply with the word OK.") and the -smoke call in cmd/server; none
// of them produces a recorded prediction.
func Prompts() []Prompt {
	prec := []domain.Ruling{{ID: "N300001", Date: fixtureDate, Facts: "A motor made in China is fitted in Vietnam.",
		Holding: "The country of origin is China.", Reasoning: "The motor imparts the essential character."}}
	pred := domain.Prediction{Origin: "China", Confidence: 0.82, KeyFactors: []string{"motor made in China"},
		Reasoning: "The Chinese motor imparts the essential character (N300001)."}
	answers, _ := clarify.AppendAnswers(fixtureFacts, []clarify.Answer{
		{Question: "Where is the motor wound?", Answer: "In China. The supplier did not say where the magnets are made."}})
	task := verifier.Task{FactsA: fixtureFacts, FactsB: fixtureFacts + " The motor moves to Thailand.",
		Target: "Thailand", Before: fixtureDate, KnownOriginA: "China", KnownRulingA: "N300001"}
	return []Prompt{
		{"engine.system", engine.PromptVersion, withSchema(engine.System, engine.Schema)},
		{"engine.user", engine.PromptVersion, engine.RenderUser(fixtureFacts, prec)},
		// The user message with "CBP REASONING:" lines (textile-v2 in
		// production); recorded as <version>+reasoning-v1.
		{"engine.user_reasoning", engine.PromptVersion + "+" + engine.ReasoningVersion, engine.RenderUserWithReasoning(fixtureFacts, prec)},
		{"engine.rules", engine.RulesVersion, engine.Rules},
		{"engine.rules2", engine.RulesVersion2, engine.Rules2},
		// The D650 component checklists (eval run -st-prompt ck1|ck2), with
		// their answer schemas.
		{"engine.st_checklist1", engine.STChecklistVersion1, withSchema(engine.STChecklistSystem1, engine.STChecklistSchema1)},
		{"engine.st_checklist2", engine.STChecklistVersion2, withSchema(engine.STChecklistSystem2, engine.STChecklistSchema2)},
		{"engine.textile", engine.TextileVersion, engine.TextileSystem},
		{"engine.textile2", engine.TextileVersion2, engine.TextileSystem2},
		// The Part 102 and pharmaceutical engines' prompts: case predictions,
		// and since D540 every plan search on a Part 102 case.
		{"engine.usmca", engine.USMCAVersion, engine.USMCASystem},
		// usmca-v2 (D550): the prompt that applies the quoted 102.20 rows,
		// and the quoted text for a fixture naming subheading 8414.30.
		{"engine.usmca2", engine.USMCAVersion2, engine.USMCASystem2},
		{"engine.usmca2.rule_text", engine.USMCAVersion2, usmcaRuleTextFixture()},
		// usmca-v5 (D602): the production Part 102 prompt, a short 102.11
		// checklist, with its answer schema.
		{"engine.usmca5", engine.USMCAVersion5, withSchema(engine.USMCASystem5, engine.FailingChecklistSchema)},
		{"engine.pharma", engine.PharmaVersion, engine.PharmaSystem},
		{"router.system", router.PromptVersion, withSchema(mustRouterSystem(router.PromptVersion), router.Schema)},
		{"router.user", router.PromptVersion, router.RenderUser(fixtureFacts)},
		// Router versions kept selectable for evaluation (eval route, D230).
		{"router.system.v2", router.PromptV2, withSchema(mustRouterSystem(router.PromptV2), router.Schema)},
		{"router.system.v3", router.PromptV3, withSchema(mustRouterSystem(router.PromptV3), router.Schema)},
		{"router.system.v4", router.PromptV4, withSchema(mustRouterSystem(router.PromptV4), router.Schema)},
		{"clarify.system", clarify.PromptVersion, withSchema(clarify.System, clarify.Schema)},
		{"clarify.review", clarify.PromptVersion, clarify.RenderReview(fixtureFacts, pred, prec)},
		{"clarify.answers", clarify.AnswersVersion, answers},
		{"extract.request", extract.PromptVersion, firstRequest(func(m llm.Model) {
			_, _ = extract.New(m, "m").Extract(context.Background(), fixtureFacts+"\n\nThe housing is moulded in Vietnam.", "Widget", fixtureTemplate)
		})},
		// Import from an image or scan: system, the user text listing the
		// files, the prepared text and the schema. The media bytes are never part
		// of a request: they are read locally.
		{"extract.media_request", extract.MediaPromptVersion, firstRequest(func(m llm.Model) {
			_, _ = extract.New(m, "m").WithPreparer(fixturePrep{}).ExtractMedia(context.Background(), []extract.File{
				{Info: media.Info{MIMEType: media.PNG, Bytes: 4, Width: 1200, Height: 900}, Data: []byte("\x89PNG")},
				{Info: media.Info{MIMEType: media.PDF, Bytes: 4, Pages: 2}, Data: []byte("%PDF")},
			}, "Widget", fixtureTemplate)
		})},
		{"verifier.system", verifier.PromptVersion, verifier.System(6)},
		{"verifier.task", verifier.PromptVersion, task.UserMessage()},
		{"verifier.request", verifier.PromptVersion, firstRequest(func(m llm.Model) {
			_, _ = verifier.New(m, noSearch{}, verifier.Options{Model: "m", MaxToolCalls: 6}).Verify(context.Background(), task)
		})},
		{"verifier.system2", verifier.PromptVersion2, verifier.System2(6)},
		{"verifier.request2", verifier.PromptVersion2, firstRequest(func(m llm.Model) {
			_, _ = verifier.New(m, noSearch{}, verifier.Options{Model: "m", MaxToolCalls: 6, Prompt: "v2"}).Verify(context.Background(), task)
		})},
		{"verifier.system3", verifier.PromptVersion3, verifier.System3(6)},
		{"verifier.system2-skeptic", verifier.PromptVersion2 + "-" + verifier.ViewSkeptic, verifier.SystemView(6, verifier.ViewSkeptic)},
		{"verifier.system2-product", verifier.PromptVersion2 + "-" + verifier.ViewProduct, verifier.SystemView(6, verifier.ViewProduct)},
		{"nearmiss.system", nearmiss.PromptVersion, withSchema(nearmiss.System, nearmiss.Schema)},
		{"nearmiss.user", nearmiss.PromptVersion, nearmiss.RenderUser(task.FactsB, "N300001",
			"[N300001 | 2025-01-02] Widget\nFACTS: A motor made in China is fitted in Vietnam.\nCBP ANALYSIS AND HOLDING: The motor imparts the essential character; China.")},
		{"nearmiss.map.system", nearmiss.MapPromptVersion, withSchema(nearmiss.MapSystem, nearmiss.MapSchema)},
		{"nearmiss.map.user", nearmiss.MapPromptVersion, nearmiss.RenderMap("Make the motor in Vietnam as well.",
			[]domain.OperationGroup{{ID: "motor", Name: "Motor", Operations: []string{"wind the motor"}, Components: []string{"motor"}}})},
		{"caseagent.system", caseagent.PromptVersion, caseagent.System},
		{"caseagent.request", caseagent.PromptVersion, firstRequest(func(m llm.Model) {
			_, _ = caseagent.New(m, "m", noSearch{}, nil).Ask(context.Background(), caseagent.Input{Question: "Why China?",
				History: []caseagent.Turn{{Question: "What decides origin?", Answer: "The motor (N300001)."}},
				Facts:   fixtureFacts, Date: fixtureDate})
		})},
	}
}

var fixtureTemplate = &planner.Template{Family: "widget", Groups: []planner.TemplateGroup{
	{OperationGroup: domain.OperationGroup{ID: "motor", Name: "Motor", Operations: []string{"wind", "fit magnets"}}, Movable: true}}}

// noSearch is a Searcher for capturing requests; the capturing model ends
// the run before any tool is called.
type noSearch struct{}

func (noSearch) Search(context.Context, string, time.Time, map[string]bool) ([]verifier.Hit, error) {
	return nil, nil
}

func (noSearch) Read(context.Context, string, time.Time, map[string]bool) (string, error) {
	return "", nil
}

var errCaptured = errors.New("promptsnap: request captured")

// firstRequest runs send against a fake model that fails its first call
// and returns that call's request as JSON: everything the model is given
// except the model ID and token limit.
func firstRequest(send func(llm.Model)) string {
	f := &llm.Fake{Respond: func(llm.Request) (llm.Response, error) { return llm.Response{}, errCaptured }}
	send(f)
	calls := f.Calls()
	if len(calls) == 0 {
		panic("promptsnap: no model call captured")
	}
	r := calls[0]
	b, err := json.Marshal(struct {
		System     string         `json:"system"`
		Messages   []llm.Message  `json:"messages"`
		Tools      []llm.Tool     `json:"tools"`
		JSONSchema map[string]any `json:"json_schema"`
		SchemaName string         `json:"schema_name"`
	}{r.System, r.Messages, r.Tools, r.JSONSchema, r.SchemaName})
	if err != nil {
		panic(fmt.Sprintf("promptsnap: request: %v", err))
	}
	return string(b)
}

func withSchema(system string, schema map[string]any) string {
	b, err := json.Marshal(schema) // map keys are sorted, so this is stable
	if err != nil {
		panic(fmt.Sprintf("promptsnap: schema: %v", err))
	}
	return system + "\n\n[schema] " + string(b)
}

// Entry is one prompt's fingerprint.
type Entry struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

// Snapshot is snapshot.json.
type Snapshot struct {
	Doc     string           `json:"_doc"`
	Prompts map[string]Entry `json:"prompts"`
}

const doc = "SHA-256 of every model prompt and the version it is recorded under (D72). " +
	"Regenerate with: cd backend && go test ./internal/promptsnap -update. " +
	"The test refuses to update while a prompt's text changed and its version did not."

// Take fingerprints the current prompts.
func Take() Snapshot {
	s := Snapshot{Doc: doc, Prompts: map[string]Entry{}}
	for _, p := range Prompts() {
		s.Prompts[p.Name] = Entry{Version: p.Version, SHA256: fingerprint(p.Text)}
	}
	return s
}

func fingerprint(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// Load reads a snapshot file.
func Load(path string) (Snapshot, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, fmt.Errorf("promptsnap: %w", err)
	}
	var s Snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return Snapshot{}, fmt.Errorf("promptsnap: %s: %w", path, err)
	}
	return s, nil
}

// Write saves the snapshot as indented JSON.
func (s Snapshot) Write(path string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// Kind classifies a difference between the committed and current snapshot.
type Kind int

const (
	// Unbumped: the text changed and the version did not. Never accepted.
	Unbumped Kind = iota + 1
	// Stale: the snapshot is behind (a version was bumped, a prompt was
	// added or removed). Accepted by regenerating the snapshot.
	Stale
)

// Problem is one difference.
type Problem struct {
	Name string
	Kind Kind
	Msg  string
}

// Diff compares the committed snapshot (old) with the current one (cur),
// in prompt-name order.
func Diff(old, cur Snapshot) []Problem {
	var out []Problem
	names := map[string]bool{}
	for n := range old.Prompts {
		names[n] = true
	}
	for n := range cur.Prompts {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	slices.Sort(sorted)
	for _, n := range sorted {
		o, inOld := old.Prompts[n]
		c, inCur := cur.Prompts[n]
		switch {
		case !inOld:
			out = append(out, Problem{n, Stale, fmt.Sprintf("new prompt %s (%s) is not in the snapshot", n, c.Version)})
		case !inCur:
			out = append(out, Problem{n, Stale, fmt.Sprintf("prompt %s (%s) was removed", n, o.Version)})
		case o.SHA256 != c.SHA256 && o.Version == c.Version:
			out = append(out, Problem{n, Unbumped, fmt.Sprintf(
				"prompt %s changed but its version is still %q: bump the version constant, run the live slice "+
					"(cd backend && EVAL_SLICE=on go run ./cmd/eval slice, or the \"Eval slice\" workflow) "+
					"and record the result, then go test ./internal/promptsnap -update", n, c.Version)})
		case o.Version != c.Version:
			out = append(out, Problem{n, Stale, fmt.Sprintf("prompt %s moved from %s to %s", n, o.Version, c.Version)})
		}
	}
	return out
}

func mustRouterSystem(version string) string {
	s, ok := router.SystemFor(version)
	if !ok {
		panic("promptsnap: no router prompt " + version)
	}
	if r := router.RuleText(version); r != "" {
		s += "\n\n[deterministic check] " + r
	}
	return s
}

// usmcaRuleTextFixture is the 102.20 text usmca-v2 quotes for facts naming
// subheading 8414.30 and 8414.90 parts (D550).
func usmcaRuleTextFixture() string {
	rules, err := tariffshift.Default()
	if err != nil {
		panic(err)
	}
	return engine.Part102RuleText(rules)(domain.Case{Facts: "You suggest the compressors are classified in subheading 8414.30, HTSUS. The stators are parts of subheading 8414.90."})
}
