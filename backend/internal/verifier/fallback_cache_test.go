package verifier

import (
	"context"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// A precedent check the fallback model answered is not cached under the
// verifier model's key; the next search asks the verifier model again
// (#1344).
func TestCacheSkipsVerdictsTheFallbackAnswered(t *testing.T) {
	down := &llm.Fake{Respond: func(llm.Request) (llm.Response, error) {
		return llm.Response{}, &llm.APIError{Provider: "fake", StatusCode: 503}
	}}
	fb, _ := scripted(
		llm.Response{ToolCalls: []llm.ToolCall{call("c1", "search_rulings", `{"query":"motor Thailand"}`)}},
		llm.Response{ToolCalls: []llm.ToolCall{call("c2", "read_ruling", `{"ruling":"N350001"}`)}},
		llm.Response{Text: `{"origin_a":"China","origin_b":"Thailand","changes_origin":true,"supporting_ruling":"N350001","confidence":0.96,"reasoning":"Like N350001."}`},
	)
	m := llm.WithFallback(down, fb, "gemini-3.8-flash")
	blobs := &memBlobs{m: map[string][]byte{}}
	c := NewCacheIn(New(m, &fakeSearch{}, Options{Model: "gemini-4-argon", MaxToolCalls: 6, MaxOutputTokens: 6000}), blobs, "gemini-4-argon")
	r, err := c.Verify(context.Background(), task())
	if err != nil {
		t.Fatal(err)
	}
	if r.FallbackCalls != 3 || !r.Verdict.PrecedentSupported {
		t.Errorf("result = %d fallback calls, verdict %+v", r.FallbackCalls, r.Verdict)
	}
	if len(blobs.m) != 0 {
		t.Error("a verdict the fallback model answered was cached under the verifier model's key")
	}
}

// The verifier model's own verdict is still cached.
func TestCacheKeepsVerdictsThePrimaryAnswered(t *testing.T) {
	f, _ := scripted(
		llm.Response{ToolCalls: []llm.ToolCall{call("c1", "search_rulings", `{"query":"motor Thailand"}`)}},
		llm.Response{Text: `{"origin_a":"China","origin_b":"Thailand","changes_origin":false,"confidence":0.4,"reasoning":"No ruling."}`},
	)
	m := llm.WithFallback(f, &llm.Fake{}, "gemini-3.8-flash")
	blobs := &memBlobs{m: map[string][]byte{}}
	c := NewCacheIn(New(m, &fakeSearch{}, Options{Model: "gemini-4-argon", MaxToolCalls: 6, MaxOutputTokens: 6000}), blobs, "gemini-4-argon")
	r, err := c.Verify(context.Background(), task())
	if err != nil {
		t.Fatal(err)
	}
	if r.FallbackCalls != 0 || len(blobs.m) != 1 {
		t.Errorf("fallback calls %d, cached entries %d; want 0 and 1", r.FallbackCalls, len(blobs.m))
	}
}

func TestMajorityCarriesFallbackCalls(t *testing.T) {
	m := NewMajority(fallbackChecker{}, 3).(*Majority)
	r, err := m.Verify(context.Background(), Task{})
	if err != nil || r.FallbackCalls != 3 {
		t.Errorf("majority = %d fallback calls, %v", r.FallbackCalls, err)
	}
}

type fallbackChecker struct{}

func (fallbackChecker) Verify(context.Context, Task) (Result, error) {
	return Result{FallbackCalls: 1}, nil
}
