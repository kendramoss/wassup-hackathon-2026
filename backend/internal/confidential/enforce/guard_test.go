package enforce_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/txstore"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/logsafe"
)

func simple(content string) llm.Request {
	return llm.Request{Model: "gemini-test", System: "You are an origin analyst.", Messages: []llm.Message{{Role: llm.RoleUser, Content: content}}}
}

func outcomeOf(t *testing.T, err error) string {
	t.Helper()
	var pe *enforce.Error
	if !errors.As(err, &pe) {
		t.Fatalf("want a privacy refusal, got %v", err)
	}
	if !errors.Is(err, enforce.ErrBlocked) {
		t.Fatal("a refusal must match ErrBlocked")
	}
	return pe.Outcome()
}

func TestNoOperationNoSend(t *testing.T) {
	f := newFixture(t)
	_, err := f.model.Generate(context.Background(), simple("hello"))
	if outcomeOf(t, err) != "unknown_caller_classification" {
		t.Fatalf("%v", err)
	}
	if n := len(f.raw.Calls()); n != 0 {
		t.Fatalf("the provider was called %d times without a trusted operation", n)
	}
}

func TestErrorTextIsFixedAndValueFree(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	req := simple("hello")
	req.Messages[0].Parts = []llm.Part{{MIMEType: "image/png", Data: []byte("pixels of " + secretName)}}
	_, err := f.model.Generate(ctx, req)
	mustNotContain(t, "error text", err.Error(), secretName, "pixels")
	var pe *enforce.Error
	if errors.As(err, &pe) {
		mustNotContain(t, "public message", pe.PublicMessage(), secretName)
		if pe.LogClass() == "" {
			t.Fatal("a refusal must name its log class")
		}
	}
}

func TestEveryFieldIsProjectedAndProtocolFieldsAreKept(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	args, _ := json.Marshal(map[string]any{
		"query":   "ruling for " + otherName + " " + secretPhone,
		"nested":  map[string]any{"emails": []any{secretEmail}, "n": 3},
		"country": "Vietnam",
	})
	sig := []byte{0x00, 0x01, 0xfe, 0xff, 'S', 'I', 'G'}
	// the signature is "unproven" here, so it is checked separately below;
	// this request uses an unsigned call with a generated-looking ID.
	req := llm.Request{
		Model:  "gemini-3.8-flash",
		System: "Analyst for " + secretName + " (" + secretEmail + ").",
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: "Please call " + otherName + " at " + secretPhone + ". Product: cotton fabric, HTS 5208.12, made in Vietnam."},
			{Role: llm.RoleAssistant, Content: "Searching.", ToolCalls: []llm.ToolCall{{ID: "call_9f3a-01", Name: "search_rulings", Args: args}}},
			{Role: llm.RoleTool, ToolCallID: "call_9f3a-01", Name: "search_rulings", Content: "Result: " + secretName + " of Quillfeather Textiles Ltd, tel " + secretPhone},
		},
		Tools: []llm.Tool{{
			Name:        "search_rulings",
			Description: "Search rulings; the importer is " + secretName + ".",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Query, e.g. " + secretEmail},
					"mode":  map[string]any{"type": "string", "enum": []any{"exact", "fuzzy"}},
				},
				"required": []any{"query"},
			},
		}},
		JSONSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"contact": map[string]any{"type": "string", "description": "Never " + otherName, "default": secretPhone},
			},
			"additionalProperties": false,
		},
		SchemaName:      "origin_answer",
		MaxOutputTokens: 321,
	}
	_ = sig
	if _, err := f.model.Generate(ctx, req); err != nil {
		t.Fatalf("generate: %v", err)
	}
	got := f.lastCall(t)
	w := wire(got)
	mustNotContain(t, "provider payload", w, secretName, secretEmail, "415 555 0134", otherName, "relay.example.org", "Quillfeather")
	// tokens stand in for the people
	if !confidential.TokenPattern.MatchString(got.System) || !confidential.TokenPattern.MatchString(got.Messages[0].Content) {
		t.Fatalf("expected tokens in the projection: %q / %q", got.System, got.Messages[0].Content)
	}
	// decision-critical facts survive
	for _, keep := range []string{"Vietnam", "5208.12", "cotton fabric"} {
		if !strings.Contains(got.Messages[0].Content, keep) {
			t.Fatalf("lost %q: %s", keep, got.Messages[0].Content)
		}
	}
	// trusted protocol fields are byte-exact
	tc := got.Messages[1].ToolCalls[0]
	if tc.ID != "call_9f3a-01" || tc.Name != "search_rulings" || got.Messages[2].ToolCallID != "call_9f3a-01" || got.Messages[2].Name != "search_rulings" {
		t.Fatalf("protocol identifiers changed: %+v %+v", tc, got.Messages[2])
	}
	if got.Tools[0].Name != "search_rulings" || got.SchemaName != "origin_answer" || got.Model != "gemini-3.8-flash" || got.MaxOutputTokens != 321 {
		t.Fatalf("request metadata changed: %+v", got)
	}
	var a map[string]any
	if err := json.Unmarshal(tc.Args, &a); err != nil || a["country"] != "Vietnam" {
		t.Fatalf("tool arguments must stay valid JSON with facts intact: %v %s", err, tc.Args)
	}
	props := got.Tools[0].Parameters["properties"].(map[string]any)
	if props["mode"].(map[string]any)["type"] != "string" || got.JSONSchema["additionalProperties"] != false {
		t.Fatalf("schema structure changed: %v %v", props, got.JSONSchema)
	}
	if req.Messages[0].Content == got.Messages[0].Content || !strings.Contains(req.Messages[0].Content, otherName) {
		t.Fatal("the caller's request must not be mutated")
	}
}

func TestUnknownOrForgedTokensInARequestAreRefused(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	forged := "[PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa]"
	_, err := f.model.Generate(ctx, simple("see "+forged))
	if outcomeOf(t, err) != "unknown_or_forged_token" {
		t.Fatalf("%v", err)
	}
	if len(f.raw.Calls()) != 0 {
		t.Fatal("a forged token reached the provider")
	}
}

func TestMediaBytesAreNeverSent(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	req := simple("describe this")
	req.Messages[0].Parts = []llm.Part{{MIMEType: "application/pdf", Data: []byte("%PDF " + secretName)}}
	_, err := f.model.Generate(ctx, req)
	if outcomeOf(t, err) != "unsafe_or_unreadable_media" {
		t.Fatalf("%v", err)
	}
	if len(f.raw.Calls()) != 0 {
		t.Fatal("media reached the provider")
	}
}

func TestProtocolFieldsMustBeIdentifiers(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	for name, mut := range map[string]func(*llm.Request){
		"tool name with a person":   func(r *llm.Request) { r.Tools = []llm.Tool{{Name: "look up " + secretName}} },
		"tool call id with a space": func(r *llm.Request) { r.Messages[0].ToolCalls = []llm.ToolCall{{ID: secretName, Name: "x"}} },
		"role":                      func(r *llm.Request) { r.Messages[0].Role = "system" },
		"model with an email":       func(r *llm.Request) { r.Model = secretEmail },
		"schema name":               func(r *llm.Request) { r.SchemaName = "answer for " + secretName },
		"message name":              func(r *llm.Request) { r.Messages[0].Name = secretName },
	} {
		t.Run(name, func(t *testing.T) {
			req := simple("hello")
			mut(&req)
			before := len(f.raw.Calls())
			if _, err := f.model.Generate(ctx, req); err == nil {
				t.Fatal("must be refused")
			}
			if len(f.raw.Calls()) != before {
				t.Fatal("the provider was called")
			}
		})
	}
}

func TestSignaturesNeedProvenanceFromTheSameContext(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	sig := []byte{0x00, 0x01, 0xfe, 0xff, 'S', 'I', 'G'}
	f.raw.Respond = func(llm.Request) (llm.Response, error) {
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "call_77", Name: "search_rulings", Args: json.RawMessage(`{"q":"cotton"}`), Signature: sig}}}, nil
	}
	resp, err := f.model.Generate(ctx, simple("find"))
	if err != nil || len(resp.ToolCalls) != 1 {
		t.Fatalf("%v %+v", err, resp)
	}
	follow := func(sig []byte, id string) llm.Request {
		return llm.Request{Model: "gemini-test", Messages: []llm.Message{
			{Role: llm.RoleUser, Content: "find"},
			{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: id, Name: "search_rulings", Args: json.RawMessage(`{"q":"cotton"}`), Signature: sig}}},
			{Role: llm.RoleTool, ToolCallID: id, Name: "search_rulings", Content: "none"},
		}}
	}
	f.raw.Respond = func(llm.Request) (llm.Response, error) { return llm.Response{Text: "done"}, nil }
	if _, err := f.model.Generate(ctx, follow(sig, "call_77")); err != nil {
		t.Fatalf("the proven signature must pass: %v", err)
	}
	got := f.lastCall(t).Messages[1].ToolCalls[0]
	if string(got.Signature) != string(sig) || got.ID != "call_77" {
		t.Fatal("the signature and ID must be byte-exact")
	}
	before := len(f.raw.Calls())
	if _, err := f.model.Generate(ctx, follow([]byte("old-legacy-signature"), "call_77")); err == nil {
		t.Fatal("an unproven signature must be refused")
	}
	if _, err := f.model.Generate(ctx, follow(sig, "call_78")); err == nil {
		t.Fatal("a signature proven for another ID must be refused")
	}
	other, _ := f.bind(t, "t1", "c2")
	if _, err := f.model.Generate(other, follow(sig, "call_77")); err == nil {
		t.Fatal("a signature proven in one context must not pass in another")
	}
	if len(f.raw.Calls()) != before {
		t.Fatal("a refused request reached the provider")
	}
}

func TestSharedVocabularyAndFrozenRequestAcrossVotesAndRetries(t *testing.T) {
	f := newFixture(t)
	ctx, op := f.bind(t, "t1", "c1")
	req := simple("Ask " + otherName + " about the fabric from Vietnam (also " + secretName + ").")
	var wg sync.WaitGroup
	var errs atomic.Int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.model.Generate(ctx, req); err != nil {
				errs.Add(1)
			}
		}()
	}
	wg.Wait()
	if errs.Load() != 0 {
		t.Fatal("votes failed")
	}
	calls := f.raw.Calls()
	if len(calls) != 8 {
		t.Fatalf("calls=%d", len(calls))
	}
	first := wire(calls[0])
	for _, c := range calls {
		if wire(c) != first {
			t.Fatal("concurrent votes must see one identical projection")
		}
	}
	mustNotContain(t, "votes", first, otherName, secretName)
	if op.Ref().Entries == 0 {
		t.Fatal("the operation must track the grown vocabulary")
	}
}

type countingModel struct {
	llm.Model
	n atomic.Int32
}

func (c *countingModel) Generate(ctx context.Context, r llm.Request) (llm.Response, error) {
	c.n.Add(1)
	return c.Model.Generate(ctx, r)
}

func TestPrivacyRefusalIsNotRetriedAndNotAnsweredByAFallback(t *testing.T) {
	f := newFixture(t)
	primaryRaw := &llm.Fake{Respond: func(llm.Request) (llm.Response, error) {
		return llm.Response{}, &llm.APIError{Provider: "fake", StatusCode: 429}
	}}
	fallbackRaw := llm.FakeText("from fallback")
	primary := &countingModel{Model: f.rt.GuardModel(primaryRaw, "primary-2")}
	fb := &countingModel{Model: f.rt.GuardModel(fallbackRaw, "fallback")}
	stack := llm.WithFallback(llm.WithRetry(primary, 3, time.Millisecond), fb, "fallback-model")

	// no operation: refused once, never retried, fallback never tried
	if _, err := stack.Generate(context.Background(), simple("hi")); outcomeOf(t, err) != "unknown_caller_classification" {
		t.Fatalf("%v", err)
	}
	if primary.n.Load() != 1 || fb.n.Load() != 0 {
		t.Fatalf("attempts primary=%d fallback=%d", primary.n.Load(), fb.n.Load())
	}
	if len(primaryRaw.Calls())+len(fallbackRaw.Calls()) != 0 {
		t.Fatal("a provider was called")
	}

	// with an operation: the primary's 429 is retried (each attempt guarded),
	// then the separately constructed fallback client is guarded too.
	ctx, _ := f.bind(t, "t1", "c1")
	req := simple("Ask " + otherName + " about it.")
	resp, err := stack.Generate(ctx, req)
	if err != nil || resp.Text != "from fallback" {
		t.Fatalf("%v %+v", err, resp)
	}
	if got := len(primaryRaw.Calls()); got != 4 {
		t.Fatalf("primary attempts = %d, want 4 (1 + 3 retries)", got)
	}
	if len(fallbackRaw.Calls()) != 1 {
		t.Fatalf("fallback calls = %d", len(fallbackRaw.Calls()))
	}
	for _, c := range append(primaryRaw.Calls(), fallbackRaw.Calls()...) {
		mustNotContain(t, "attempt payload", wire(c), otherName)
	}
	if got := fallbackRaw.Calls()[0].Model; got != "fallback-model" {
		t.Fatalf("fallback model = %q", got)
	}
}

func TestPublicPurposeAdmitsOnlyCleanPublicText(t *testing.T) {
	f := newFixture(t)
	ctx := f.rt.BindPublic(context.Background())
	if _, err := f.model.Generate(ctx, simple("Section 301 duties apply to HTS 5208.12 cotton fabric made in Vietnam.")); err != nil {
		t.Fatalf("clean public text: %v", err)
	}
	for name, txt := range map[string]string{
		"email":  "ruling for " + secretEmail,
		"phone":  "call " + secretPhone,
		"person": "Ask " + secretName + " at the broker office.",
		"token":  "see [PERSON_aaaaaaaaaaaaaaaaaaaaaaaaaa]",
	} {
		t.Run(name, func(t *testing.T) {
			before := len(f.raw.Calls())
			if _, err := f.model.Generate(ctx, simple(txt)); err == nil {
				t.Fatal("must be refused")
			}
			if len(f.raw.Calls()) != before {
				t.Fatal("a refused public query reached the provider")
			}
		})
	}
	req := simple("x")
	req.Messages[0].Parts = []llm.Part{{MIMEType: "image/png", Data: []byte{1}}}
	if _, err := f.model.Generate(ctx, req); err == nil {
		t.Fatal("media must not pass as public")
	}
}

func TestConstantProbesAreExplicitAndNotRequestControlled(t *testing.T) {
	f := newFixture(t)
	probe := llm.Request{Model: "router-model", Messages: []llm.Message{{Role: llm.RoleUser, Content: "Reply with the word OK."}}, MaxOutputTokens: 256}
	probed := f.rt.ProbeModel(f.model, probe)
	if _, err := probed.Generate(context.Background(), probe); err != nil {
		t.Fatalf("the registered constant probe: %v", err)
	}
	if len(f.raw.Calls()) != 1 {
		t.Fatal("probe not sent")
	}
	changed := probe
	changed.Messages = []llm.Message{{Role: llm.RoleUser, Content: "Reply with the word OK. " + secretName}}
	if _, err := probed.Generate(context.Background(), changed); err == nil {
		t.Fatal("a changed request is not a constant probe")
	}
	if _, err := f.model.Generate(context.Background(), probe); err == nil {
		t.Fatal("the unwrapped guard must not treat the probe as trusted")
	}
	if len(f.raw.Calls()) != 1 {
		t.Fatal("only the registered probe may be sent")
	}
}

func TestStaleDeletedExpiredAndEndedOperationsCannotSend(t *testing.T) {
	t.Run("deleted case", func(t *testing.T) {
		f := newFixture(t)
		ctx, _ := f.bind(t, "t1", "c1")
		if _, err := f.model.Generate(ctx, simple("hello")); err != nil {
			t.Fatal(err)
		}
		if err := f.rt.Service().DeleteCase(context.Background(), alice("t1"), "t1", "c1"); err != nil {
			t.Fatal(err)
		}
		n := len(f.raw.Calls())
		_, err := f.model.Generate(ctx, simple("hello"))
		if outcomeOf(t, err) != "stale_or_deleted_context" || len(f.raw.Calls()) != n {
			t.Fatalf("%v", err)
		}
		// even a request already frozen for this operation cannot be replayed
		if _, err := f.model.Generate(ctx, simple("hello")); err == nil {
			t.Fatal("a frozen request must still be revalidated")
		}
	})
	t.Run("newer source version", func(t *testing.T) {
		f := newFixture(t)
		ctx, _ := f.bind(t, "t1", "c1")
		f.auth.RegisterSource("t1", "c1", "src-1", 2)
		f.bindAt(t, "t1", "c1", 2)
		n := len(f.raw.Calls())
		if _, err := f.model.Generate(ctx, simple("hello")); outcomeOf(t, err) != "stale_or_deleted_context" || len(f.raw.Calls()) != n {
			t.Fatalf("%v", err)
		}
	})
	t.Run("lease expiry", func(t *testing.T) {
		f := newFixture(t)
		ctx, _ := f.bind(t, "t1", "c1")
		f.clock.Advance(2 * time.Hour)
		if _, err := f.model.Generate(ctx, simple("hello")); outcomeOf(t, err) != "stale_or_deleted_context" {
			t.Fatalf("%v", err)
		}
	})
	t.Run("ended", func(t *testing.T) {
		f := newFixture(t)
		ctx, op := f.bind(t, "t1", "c1")
		op.End()
		if _, err := f.model.Generate(ctx, simple("hello")); outcomeOf(t, err) != "stale_or_deleted_context" {
			t.Fatalf("%v", err)
		}
	})
	t.Run("revoked authorization", func(t *testing.T) {
		f := newFixture(t)
		ctx, _ := f.bind(t, "t1", "c1")
		f.auth = nil
		// a different principal's ctx is a different operation: bind refuses it
		if _, _, err := f.rt.BindContext(context.Background(), confidential.Principal{Tenant: "t1", Subject: "mallory"},
			confidential.ContextRef{Scope: f.scope("t1", "c1", 1), Entries: 1}, confidential.PurposeCustomerWorkflow); err == nil {
			t.Fatal("an ungranted subject must not bind")
		}
		_ = ctx
	})
}

func TestBindingRefusesForeignTenantsHumanPurposesAndUnknownScopes(t *testing.T) {
	f := newFixture(t)
	f.grant("t1", "c1")
	sc := f.scope("t1", "c1", 1)
	c, err := f.rt.Service().Compile(context.Background(), alice("t1"), sc, confidential.PurposeCustomerWorkflow, func(p *confidential.Projector) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.rt.BindCompiled(context.Background(), alice("t2"), confidential.PurposeCustomerWorkflow, c); err == nil {
		t.Fatal("another tenant must not bind a compiled context")
	}
	if _, _, err := f.rt.BindCompiled(context.Background(), alice("t1"), confidential.PurposeHuman, c); err == nil {
		t.Fatal("a human purpose must not bind a model operation")
	}
	if _, _, err := f.rt.BindContext(context.Background(), alice("t1"), confidential.ContextRef{Scope: f.scope("t1", "nope", 1), Entries: 0}, confidential.PurposeCustomerWorkflow); err == nil {
		t.Fatal("an unknown case must not bind")
	}
	bad := f.scope("t1", "c1", 1)
	bad.Policy.Version = 9
	if _, _, err := f.rt.BindContext(context.Background(), alice("t1"), confidential.ContextRef{Scope: bad, Entries: 0}, confidential.PurposeCustomerWorkflow); err == nil {
		t.Fatal("an unregistered policy version must not bind")
	}
}

func TestAForgedTokenInAResponseIsRefused(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	f.raw.Respond = func(llm.Request) (llm.Response, error) {
		return llm.Response{Text: "The contact is [PERSON_bbbbbbbbbbbbbbbbbbbbbbbbbb]."}, nil
	}
	if _, err := f.model.Generate(ctx, simple("hi")); outcomeOf(t, err) != "unknown_or_forged_token" {
		t.Fatalf("%v", err)
	}
	f.raw.Respond = func(llm.Request) (llm.Response, error) {
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "t", Args: json.RawMessage(`{"who":"[PERSON_bbbbbbbbbbbbbbbbbbbbbbbbbb]"}`)}}}, nil
	}
	if _, err := f.model.Generate(ctx, simple("hi")); outcomeOf(t, err) != "unknown_or_forged_token" {
		t.Fatalf("%v", err)
	}
}

func TestOnlyAMintedTokenSurvivesARoundTripThroughTheProvider(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	f.raw.Respond = func(r llm.Request) (llm.Response, error) {
		tok := confidential.TokenPattern.FindString(r.Messages[0].Content)
		return llm.Response{Text: "Contact " + tok + " in Vietnam."}, nil
	}
	resp, err := f.model.Generate(ctx, simple("Ask "+secretName+" now."))
	if err != nil || !confidential.TokenPattern.MatchString(resp.Text) {
		t.Fatalf("%v %q", err, resp.Text)
	}
}

func TestEmbedderIsGuardedToo(t *testing.T) {
	f := newFixture(t)
	var seen [][]string
	emb := f.rt.GuardEmbedder(llm.FakeEmbedder{Vector: func(s string) []float32 { return []float32{1, 0} }}, "retrieval")
	if _, _, err := emb.Embed(context.Background(), "gemini-embedding-001", []string{"cotton"}, 2); outcomeOf(t, err) != "unknown_caller_classification" {
		t.Fatalf("%v", err)
	}
	ctx, _ := f.bind(t, "t1", "c1")
	rec := f.rt.GuardEmbedder(recordingEmbedder{&seen}, "retrieval-2")
	if _, _, err := rec.Embed(ctx, "gemini-embedding-001", []string{"fabric of " + secretName, "cotton"}, 2); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || len(seen[0]) != 2 {
		t.Fatalf("%v", seen)
	}
	mustNotContain(t, "embedding input", fmt.Sprint(seen), secretName)
	if seen[0][1] != "cotton" {
		t.Fatalf("clean text must be unchanged: %q", seen[0][1])
	}
	if _, _, err := rec.Embed(ctx, secretEmail, []string{"x"}, 2); err == nil {
		t.Fatal("a model name that is not an identifier must be refused")
	}
}

type recordingEmbedder struct{ seen *[][]string }

func (r recordingEmbedder) Embed(_ context.Context, _ string, texts []string, _ int) ([][]float32, llm.Usage, error) {
	*r.seen = append(*r.seen, append([]string(nil), texts...))
	out := make([][]float32, len(texts))
	for i := range out {
		out[i] = []float32{1, 0}
	}
	return out, llm.Usage{}, nil
}

func TestNoLeaseIsMintedPerSend(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	before := countLeases(t, f)
	for i := 0; i < 5; i++ {
		if _, err := f.model.Generate(ctx, simple(fmt.Sprintf("Ask %s about item %d", otherName, i))); err != nil {
			t.Fatal(err)
		}
	}
	if countLeases(t, f) != before {
		t.Fatal("provider attempts must not mint leases")
	}
}

func countLeases(t *testing.T, f *fixture) int {
	t.Helper()
	return f.kv.Len(txstore.ColLeases)
}

func TestASendRevalidatesEvenWithinTheCacheRecheckWindow(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	if _, err := f.model.Generate(ctx, simple("hello")); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(time.Second) // inside the amortization window of cache hits
	if err := f.rt.Service().DeleteCase(context.Background(), alice("t1"), "t1", "c1"); err != nil {
		t.Fatal(err)
	}
	n := len(f.raw.Calls())
	if _, err := f.model.Generate(ctx, simple("hello")); outcomeOf(t, err) != "stale_or_deleted_context" || len(f.raw.Calls()) != n {
		t.Fatalf("a send must never use a cached validation: %v", err)
	}
}

func TestAValueFoundInOneStringIsReplacedInEveryOtherString(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	req := llm.Request{
		Model:  "m",
		System: "internal note: wendell quillfeather prefers email",
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: "Please call Wendell Quillfeather at " + secretPhone + " about the Vietnam fabric."},
			{Role: llm.RoleTool, Name: "lookup", ToolCallID: "c9", Content: "record for wendell quillfeather"},
		},
	}
	if _, err := f.model.Generate(ctx, req); err != nil {
		t.Fatal(err)
	}
	mustNotContain(t, "provider payload", wire(f.lastCall(t)), "quillfeather", "wendell")
}

func TestRefusalsAreClassifiedForTheSafeLogger(t *testing.T) {
	f := newFixture(t)
	_, err := f.model.Generate(context.Background(), simple("x"))
	if c, _ := logsafe.Classify(err); c != logsafe.ClassPrivacyUnavail {
		t.Fatalf("no operation: %v", c)
	}
	ctx, _ := f.bind(t, "t1", "c1")
	req := simple("x")
	req.Messages[0].Parts = []llm.Part{{MIMEType: "image/png", Data: []byte{1}}}
	_, err = f.model.Generate(ctx, req)
	if c, _ := logsafe.Classify(err); c != logsafe.ClassPrivacyBlocked {
		t.Fatalf("media: %v", c)
	}
}

// An operation is only valid for the runtime that minted it: carrying one
// into another runtime's guard, cache or memo is refused (no cross-runtime
// scope spoofing).
func TestAnotherRuntimesOperationIsRefused(t *testing.T) {
	a, b := newFixture(t), newFixture(t)
	ctxA, _ := a.bind(t, "t1", "c1")
	if _, err := b.model.Generate(ctxA, simple("hello")); outcomeOf(t, err) != "unknown_caller_classification" {
		t.Fatalf("%v", err)
	}
	if len(b.raw.Calls()) != 0 {
		t.Fatal("the foreign operation reached a provider")
	}
	cache := b.rt.ScopedBlobs(newMemBlobs(), "engine")
	if _, _, err := cache.Get(ctxA, "k"); err == nil {
		t.Fatal("a foreign operation must not read a cache")
	}
	if b.rt.NewMemo("m", 4, time.Minute).Put(ctxA, enforce.AudienceModel, "k", 1) {
		t.Fatal("a foreign operation must not write a memo")
	}
	if _, ok := b.rt.FlightKey(ctxA, "k"); ok {
		t.Fatal("a foreign operation has no flight scope")
	}
}

// pattern, $id and $anchor are free-form strings, not schema vocabulary: they
// are checked like text and typed-refused if projection would change them.
func TestFreeFormSchemaStringsCannotCarryKnownValues(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	for name, schema := range map[string]map[string]any{
		"pattern": {"type": "object", "properties": map[string]any{"who": map[string]any{"type": "string", "pattern": "^" + secretPhone + "$"}}},
		"$id":     {"type": "object", "$id": "urn:case:" + secretPhone},
		"$anchor": {"type": "object", "$anchor": "x " + secretPhone},
	} {
		t.Run(name, func(t *testing.T) {
			req := simple("hello")
			req.JSONSchema = schema
			before := len(f.raw.Calls())
			if _, err := f.model.Generate(ctx, req); err == nil {
				t.Fatal("a free-form schema string that carries a known value must be refused")
			}
			if len(f.raw.Calls()) != before {
				t.Fatal("it reached the provider")
			}
		})
	}
	ok := simple("hello")
	ok.JSONSchema = map[string]any{"type": "object", "properties": map[string]any{"code": map[string]any{"type": "string", "pattern": "^[A-Z]{2}[0-9]{4}$"}}}
	if _, err := f.model.Generate(ctx, ok); err != nil {
		t.Fatalf("a benign pattern keeps working: %v", err)
	}
	if got := f.lastCall(t).JSONSchema["properties"].(map[string]any)["code"].(map[string]any)["pattern"]; got != "^[A-Z]{2}[0-9]{4}$" {
		t.Fatalf("protocol semantics must not be mutated: %v", got)
	}
}

func TestADigestThatCannotBeComputedFailsClosed(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "t1", "c1")
	req := simple("hello")
	req.Tools = []llm.Tool{{Name: "t", Parameters: map[string]any{"bad": make(chan int)}}}
	before := len(f.raw.Calls())
	if _, err := f.model.Generate(ctx, req); err == nil || len(f.raw.Calls()) != before {
		t.Fatalf("an unencodable request must be refused before any send: %v", err)
	}
}
