package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func refusal(t *testing.T) error {
	t.Helper()
	rt := enforce.NewConstantOnly(time.Now)
	_, err := rt.GuardModel(llm.FakeText("x"), "t").Generate(context.Background(), llm.Request{Model: "m", Messages: []llm.Message{{Role: llm.RoleUser, Content: "Tarquin Oddleigh"}}})
	if err == nil {
		t.Fatal("expected a refusal")
	}
	return err
}

func TestPrivacyRefusalsHaveSafeTypedAPIErrors(t *testing.T) {
	a := &api{d: Deps{Logger: slog.New(slog.DiscardHandler)}}
	status, code, msg := a.errorFor(httptest.NewRequest(http.MethodGet, "/", nil), refusal(t))
	if status != http.StatusServiceUnavailable || code != "privacy_unavailable" {
		t.Fatalf("%d %s", status, code)
	}
	if strings.Contains(msg, "Tarquin") || strings.Contains(msg, "request blocked") || msg == "" {
		t.Fatalf("message must be fixed and value-free: %q", msg)
	}
}

func TestModelProbeIsTheOneConstantRequest(t *testing.T) {
	r := ModelProbeRequest("router-model")
	if r.Model != "router-model" || len(r.Messages) != 1 || r.Messages[0].Content != "Reply with the word OK." {
		t.Fatalf("%+v", r)
	}
	fake := llm.FakeText("OK")
	if err := ModelCheck("model", fake, "router-model").Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := fake.Calls(); len(got) != 1 || got[0].Messages[0].Content != r.Messages[0].Content || got[0].MaxOutputTokens != r.MaxOutputTokens {
		t.Fatalf("the check must send exactly the probe request: %+v", got)
	}
}

func TestReadinessFailureMessageIsPublicAndFixed(t *testing.T) {
	err := &enforce.ReadinessError{Reason: "the privacy store is not writable"}
	if got := checkMessage(err); got != "privacy protection is not ready: the privacy store is not writable" {
		t.Fatal(got)
	}
}

type scopeCtxKey struct{}

// A plan flight is joined and replayed only inside the scope the server's
// FlightKey assigns; a caller with no scope is never joined and never served a
// replay.
func TestPlanFlightsJoinAndReplayOnlyWithinAScope(t *testing.T) {
	f := newPlanFlights()
	f.scope = func(ctx context.Context, key string) (string, bool) {
		s, ok := ctx.Value(scopeCtxKey{}).(string)
		return s + "|" + key, ok
	}
	var runs int
	run := func(context.Context) (map[string]any, error) { runs++; return map[string]any{"n": runs}, nil }
	a := context.WithValue(context.Background(), scopeCtxKey{}, "tenant-a")
	b := context.WithValue(context.Background(), scopeCtxKey{}, "tenant-b")

	if _, _, err := f.do(a, "idem:case_x:k", "in", true, run); err != nil {
		t.Fatal(err)
	}
	if body, joined, _ := f.do(a, "idem:case_x:k", "in", true, run); !joined || body["n"] != 1 {
		t.Fatalf("same scope, same idempotency key must replay: %v %v", body, joined)
	}
	if body, joined, _ := f.do(b, "idem:case_x:k", "in", true, run); joined || body["n"] != 2 {
		t.Fatalf("another scope must not receive the replay: %v %v", body, joined)
	}
	before := runs
	for i := 0; i < 2; i++ {
		if _, joined, _ := f.do(context.Background(), "idem:case_x:k", "in", true, run); joined {
			t.Fatal("a caller without a scope must never be served a replay")
		}
	}
	if runs != before+2 {
		t.Fatalf("an unscoped caller runs its own search each time: %d", runs-before)
	}
}
