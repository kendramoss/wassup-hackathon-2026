package enforce_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential/enforce"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpprompt"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func japanProofRequest() llm.Request {
	return llm.Request{Model: "fixture", SchemaName: "jp_preference", System: jpprompt.System, Messages: []llm.Message{{Role: llm.RoleUser, Content: "TRADE AGREEMENT: JP-UK CEPA\nFINISHED GOOD TARIFF CODE: 911390\n\nPRODUCT RULE SCHEDULE\n\n[JP-UK CEPA Annex 3-B (HS 2017)]\nCTH\n\nCASE FACTS\nContact: Tarquin Oddleigh at tarquin.oddleigh@relay.example.org. Assembly in Vietnam."}}, MaxOutputTokens: 100}
}
func TestJapanPromptProofPreservesOnlyTypedPublicSegments(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "tenant-a", "jp-proof")
	req := japanProofRequest()
	proof, err := enforce.BindJapanPrompt(ctx, req, strings.Index(req.Messages[0].Content, "\nCASE FACTS\n")+len("\nCASE FACTS\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.model.Generate(proof, req); err != nil {
		t.Fatal(err)
	}
	out := f.lastCall(t)
	if out.System != jpprompt.System || !strings.Contains(out.Messages[0].Content, "TRADE AGREEMENT: JP-UK CEPA") || !strings.Contains(out.Messages[0].Content, "[JP-UK CEPA Annex 3-B (HS 2017)]") {
		t.Fatal("public literal/typed legal value lost")
	}
	mustNotContain(t, "private suffix", out.Messages[0].Content, secretEmail, secretName)
	// The same bytes without the proof must not reuse a privileged frozen entry.
	if _, err = f.model.Generate(ctx, req); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.lastCall(t).Messages[0].Content, "TRADE AGREEMENT: JP-UK CEPA") {
		t.Fatal("unmarked request reused literal-preserving cached request")
	}
	// A later valid proof still works when the unmarked pass has classified its public code.
	if _, err = f.model.Generate(proof, req); err != nil {
		t.Fatal(err)
	}
}
func TestJapanPromptProofRefusesMutationScopeAndExpiry(t *testing.T) {
	for _, kind := range []string{"request", "scope", "expired", "ended", "parts", "system", "agreement", "delimiter"} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t)
			ctx, op := f.bind(t, "tenant-a", "jp-proof")
			req := japanProofRequest()
			proof, err := enforce.BindJapanPrompt(ctx, req, strings.Index(req.Messages[0].Content, "\nCASE FACTS\n")+len("\nCASE FACTS\n"))
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "request":
				req.Messages[0].Content += " changed"
			case "scope":
				other, _ := f.bind(t, "tenant-a", "jp-other")
				foreign := mustOperation(t, other)
				var replacement *enforce.Operation
				proof, replacement, err = f.rt.BindContext(proof, foreign.Principal(), foreign.Ref(), foreign.Purpose())
				if err != nil {
					t.Fatal(err)
				}
				defer replacement.End()
			case "expired":
				f.clock.Advance(24 * time.Hour)
			case "ended":
				op.End()
			case "parts":
				req.Messages[0].Parts = []llm.Part{{MIMEType: "image/png", Data: []byte("original")}}
			case "system":
				req.System = "untrusted " + req.System
			case "agreement":
				req.Messages[0].Content = strings.Replace(req.Messages[0].Content, "JP-UK CEPA", "unknown company", 1)
			case "delimiter":
				req.Messages[0].Content = strings.ReplaceAll(req.Messages[0].Content, "CASE FACTS", "PRIVATE FACTS")
			}
			if _, err = f.model.Generate(proof, req); err == nil || len(f.raw.Calls()) != 0 {
				t.Fatal("changed/stale/foreign proof reached provider")
			}
		})
	}
}
func TestJapanPromptPrivateInventoryAndLiteralLookingSourceStayPrivate(t *testing.T) {
	f := newFixture(t)
	ctx, op := f.bind(t, "tenant-a", "jp-private")
	_, err := f.rt.Service().Prepare(ctx, op.Principal(), op.Scope(), op.Purpose(), func(p *confidential.Projector) error {
		_, e := p.Token(confidential.ClassCompany, "JP-UK CEPA")
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	req := japanProofRequest()
	req.Messages[0].Content = strings.Replace(req.Messages[0].Content, "\nCTH\n", "\nCTH\nSupplier: JP-UK CEPA at tarquin.oddleigh@relay.example.org\n", 1)
	req.Messages[0].Content += "\nCompany: JP-UK CEPA\nTRADE AGREEMENT: JP-UK CEPA\n[JP-UK CEPA Annex 3-B (HS 2017)]"
	boundary := strings.Index(req.Messages[0].Content, jpprompt.FactsDelimiter) + len(jpprompt.FactsDelimiter)
	proof, err := enforce.BindJapanPrompt(ctx, req, boundary)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.model.Generate(proof, req); err != nil {
		t.Fatal(err)
	}
	out := f.lastCall(t).Messages[0].Content
	if !strings.Contains(out, "[JP-UK CEPA Annex 3-B (HS 2017)]") {
		t.Fatal("legal citation lost")
	}
	if strings.Contains(out, "Supplier: JP-UK CEPA") || strings.Contains(strings.SplitN(out, jpprompt.FactsDelimiter, 2)[1], "JP-UK CEPA") || strings.Contains(out, secretEmail) {
		t.Fatal("private inventory or forged source literals escaped")
	}
}

func TestJapanPromptColdUnmarkedPreparationCannotPoisonMarkedRequest(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "tenant-a", "jp-unmarked-first")
	req := japanProofRequest()
	if _, err := f.model.Generate(ctx, req); err != nil {
		t.Fatal(err)
	}
	boundary := strings.Index(req.Messages[0].Content, jpprompt.FactsDelimiter) + len(jpprompt.FactsDelimiter)
	proof, err := enforce.BindJapanPrompt(ctx, req, boundary)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.model.Generate(proof, req); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.lastCall(t).Messages[0].Content, "TRADE AGREEMENT: JP-UK CEPA") {
		t.Fatal("unmarked preparation poisoned typed legal request")
	}
}

func TestJapanPromptFrozenRequestRemainsDetached(t *testing.T) {
	f := newFixture(t)
	ctx, _ := f.bind(t, "tenant-a", "jp-detach")
	req := japanProofRequest()
	boundary := strings.Index(req.Messages[0].Content, jpprompt.FactsDelimiter) + len(jpprompt.FactsDelimiter)
	proof, err := enforce.BindJapanPrompt(ctx, req, boundary)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.model.Generate(proof, req); err != nil {
		t.Fatal(err)
	}
	req.Messages[0].Content = "caller changed to " + secretEmail
	if _, err = f.model.Generate(proof, req); err == nil {
		t.Fatal("mutated proved request admitted")
	}
	f.raw.Respond = func(r llm.Request) (llm.Response, error) {
		r.Messages[0].Content = secretEmail
		return llm.Response{Text: "ok"}, nil
	}
	if _, err = f.model.Generate(proof, japanProofRequest()); err != nil {
		t.Fatal(err)
	}
	f.raw.Respond = func(r llm.Request) (llm.Response, error) {
		mustNotContain(t, "frozen proof replay", r.Messages[0].Content, secretEmail)
		return llm.Response{Text: "ok"}, nil
	}
	if _, err = f.model.Generate(proof, japanProofRequest()); err != nil {
		t.Fatal(err)
	}
}

func mustOperation(t *testing.T, ctx context.Context) *enforce.Operation {
	t.Helper()
	op, ok := enforce.OperationFrom(ctx)
	if !ok {
		t.Fatal("operation missing")
	}
	return op
}
