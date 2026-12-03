package main

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/config"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

// stuckPrimary fails or hangs every call to the primary verifier model and
// answers the fallback model at once.
type stuckPrimary struct {
	hang  bool
	mu    sync.Mutex
	calls []string
}

func (s *stuckPrimary) Provider() string { return "fake" }

func (s *stuckPrimary) Generate(ctx context.Context, req llm.Request) (llm.Response, error) {
	s.mu.Lock()
	s.calls = append(s.calls, req.Model)
	s.mu.Unlock()
	if req.Model != "gemini-4-argon" {
		return llm.Response{Text: "{}", ModelID: req.Model}, nil
	}
	if s.hang {
		<-ctx.Done()
		return llm.Response{}, ctx.Err()
	}
	return llm.Response{}, llm.ErrUnavailable
}

func (s *stuckPrimary) count(model string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, m := range s.calls {
		if m == model {
			n++
		}
	}
	return n
}

func TestVerifierModelFallsBackWithinBound(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{LLMProvider: config.ProviderFake, VerifierTimeout: 200 * time.Millisecond, VerifierMaxRetries: 1,
		FallbackVerifierModel: "gemini-3.8-flash", FallbackEngineModel: "gemini-3.8-flash", EngineAttempts: 2}
	for _, hang := range []bool{false, true} {
		base := &stuckPrimary{hang: hang}
		_, _, ver, err := buildModels(context.Background(), cfg, base, nil, newTestRuntime(t), logger, false)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		resp, err := ver.Generate(context.Background(), llm.Request{Model: "gemini-4-argon"})
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("hang=%v: %v", hang, err)
		}
		if resp.RequestedModel != "gemini-3.8-flash" {
			t.Errorf("hang=%v: answered by %q, want the fallback", hang, resp.RequestedModel)
		}
		if p, f := base.count("gemini-4-argon"), base.count("gemini-3.8-flash"); p != 2 || f != 1 {
			t.Errorf("hang=%v: primary %d fallback %d calls, want 2 and 1", hang, p, f)
		}
		if elapsed > 3*time.Second {
			t.Errorf("hang=%v: took %s, want about 2 attempts + 1 s backoff", hang, elapsed)
		}
	}
}

func TestVerifierModelFallbackOff(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{LLMProvider: config.ProviderFake, VerifierTimeout: 100 * time.Millisecond}
	base := &stuckPrimary{}
	_, _, ver, err := buildModels(context.Background(), cfg, base, nil, newTestRuntime(t), logger, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ver.Generate(context.Background(), llm.Request{Model: "gemini-4-argon"}); err == nil || !llm.Unavailable(err) {
		t.Fatalf("err = %v, want unavailable", err)
	}
	if n := base.count("gemini-4-argon"); n != 1 {
		t.Errorf("primary calls %d, want 1 (no retries)", n)
	}
}
