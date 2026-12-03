package llm

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"google.golang.org/genai"
)

// Thinking is a parsed Request.Thinking: a level or a token budget.
type Thinking struct {
	Level  string // "minimal", "low", "medium", "high"
	Budget *int32 // tokens; 0 turns thinking off on models that allow it
}

// ParseThinking reads a thinking setting. Empty is the provider default.
func ParseThinking(s string) (Thinking, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "":
		return Thinking{}, nil
	case "minimal", "low", "medium", "high":
		return Thinking{Level: s}, nil
	}
	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil || n < 0 {
		return Thinking{}, fmt.Errorf("thinking %q: want minimal, low, medium, high or a token budget >= 0", s)
	}
	b := int32(n)
	return Thinking{Budget: &b}, nil
}

func genaiThinking(s string) *genai.ThinkingConfig {
	t, err := ParseThinking(s)
	if err != nil {
		return nil
	}
	switch {
	case t.Level != "":
		return &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevel(strings.ToUpper(t.Level))}
	case t.Budget != nil:
		return &genai.ThinkingConfig{ThinkingBudget: t.Budget}
	}
	return nil
}

// WithThinking sets Request.Thinking to thinking on calls to model only.
// Empty thinking or model leaves m unchanged.
func WithThinking(m Model, model, thinking string) Model {
	if m == nil || model == "" || strings.TrimSpace(thinking) == "" {
		return m
	}
	return &thinkingModel{next: m, model: model, thinking: thinking}
}

type thinkingModel struct {
	next            Model
	model, thinking string
}

func (t *thinkingModel) Provider() string { return t.next.Provider() }

func (t *thinkingModel) Generate(ctx context.Context, req Request) (Response, error) {
	if req.Model == t.model && req.Thinking == "" {
		req.Thinking = t.thinking
	}
	return t.next.Generate(ctx, req)
}

// gateWait sums the time a call spent waiting at the pace gate, across
// retries, so the log line can split gate wait from model time.
type gateWait struct{ ns atomic.Int64 }

type gateWaitKey struct{}

func (w *gateWait) total() time.Duration {
	if w == nil {
		return 0
	}
	return time.Duration(w.ns.Load())
}

func withGateWait(ctx context.Context) (context.Context, *gateWait) {
	w := &gateWait{}
	return context.WithValue(ctx, gateWaitKey{}, w), w
}

func addGateWait(ctx context.Context, d time.Duration) {
	if w, ok := ctx.Value(gateWaitKey{}).(*gateWait); ok && d > 0 {
		w.ns.Add(int64(d))
	}
}
