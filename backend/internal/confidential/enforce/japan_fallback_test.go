package enforce_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpprompt"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

type japanTimeout struct{}

func (japanTimeout) Error() string   { return "synthetic timeout" }
func (japanTimeout) Timeout() bool   { return true }
func (japanTimeout) Temporary() bool { return true }

func bindJapanStack(t *testing.T, ctx context.Context, req llm.Request, stack llm.Model) context.Context {
	t.Helper()
	bound, err := enforce.BindJapanPrompt(ctx, req, strings.Index(req.Messages[0].Content, jpprompt.FactsDelimiter)+len(jpprompt.FactsDelimiter), stack)
	if err != nil {
		t.Fatal(err)
	}
	return bound
}
func TestJapanPromptActualConfiguredFallbackPreservesPrivacyAndLegalLiterals(t *testing.T) {
	for _, failure := range []error{&llm.APIError{StatusCode: 429}, &llm.APIError{StatusCode: 503}, &llm.APIError{StatusCode: 504}, context.DeadlineExceeded, japanTimeout{}} {
		t.Run(failure.Error(), func(t *testing.T) {
			f := newFixture(t)
			ctx, _ := f.bind(t, "tenant-a", "jp-fallback")
			f.raw.Respond = func(llm.Request) (llm.Response, error) { return llm.Response{}, failure }
			fallback := llm.FakeText("offline fallback")
			stack := llm.WithFallback(f.model, f.rt.GuardModel(fallback, "fallback"), "configured-fallback")
			req := japanProofRequest()
			proof := bindJapanStack(t, ctx, req, stack)
			response, err := stack.Generate(proof, req)
			if err != nil || len(f.raw.Calls()) != 1 || len(fallback.Calls()) != 1 || response.RequestedModel != "configured-fallback" {
				t.Fatalf("configured fallback refused: primary%d fallback%d error%v", len(f.raw.Calls()), len(fallback.Calls()), err)
			}
			for _, wireReq := range []llm.Request{f.raw.Calls()[0], fallback.Calls()[0]} {
				mustNotContain(t, "actual primary/fallback", wire(wireReq), secretName, secretEmail)
				if !strings.Contains(wireReq.Messages[0].Content, "TRADE AGREEMENT: JP-UK CEPA") || !strings.Contains(wireReq.Messages[0].Content, "[JP-UK CEPA Annex") {
					t.Fatal("fallback legal literals lost")
				}
			}
		})
	}
}
func TestJapanPromptFallbackDoesNotWeakenRequestOrRecipientBinding(t *testing.T) {
	for _, kind := range []string{"primary-success", "model", "prompt", "schema", "expired", "foreign-recipient", "private-refusal"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t)
			ctx, _ := f.bind(t, "tenant-a", "jp-fallback-control")
			fallback := llm.FakeText("offline fallback")
			target := f.rt.GuardModel(fallback, "fallback")
			if kind == "foreign-recipient" {
				other := newFixture(t)
				target = other.rt.GuardModel(fallback, "foreign")
			}
			stack := llm.WithFallback(f.model, target, "configured-fallback")
			req := japanProofRequest()
			proof := bindJapanStack(t, ctx, req, stack)
			f.raw.Respond = func(llm.Request) (llm.Response, error) { return llm.Response{}, &llm.APIError{StatusCode: 503} }
			switch kind {
			case "primary-success":
				f.raw.Respond = func(llm.Request) (llm.Response, error) { return llm.Response{Text: "primary"}, nil }
			case "model":
				req.Model = "unapproved-model"
			case "prompt":
				req.Messages[0].Content += " changed"
			case "schema":
				req.JSONSchema = map[string]any{"type": "string"}
			case "expired":
				f.clock.Advance(24 * time.Hour)
			case "private-refusal":
				req.Messages[0].Parts = []llm.Part{{MIMEType: "image/png", Data: []byte("original")}}
			}
			_, err := stack.Generate(proof, req)
			if kind == "primary-success" {
				if err != nil || len(f.raw.Calls()) != 1 || len(fallback.Calls()) != 0 {
					t.Fatal("successful primary fell back")
				}
				return
			}
			if err == nil || len(fallback.Calls()) != 0 {
				t.Fatal("invalid request/recipient/privacy gate reached fallback")
			}
			if kind != "foreign-recipient" && len(f.raw.Calls()) != 0 {
				t.Fatal("unapproved changed request reached primary")
			}
			if errors.Is(err, context.DeadlineExceeded) && kind != "expired" {
				t.Fatal("privacy refusal became timeout retry")
			}
		})
	}
}
