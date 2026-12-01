package enforce

import (
	"context"
	"strings"
	"testing"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpprompt"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

func TestJapanPromptForgedProofMetadataRefuses(t *testing.T) {
	req := llm.Request{Model: "fixture", SchemaName: "jp_preference", System: jpprompt.System, Messages: []llm.Message{{Role: llm.RoleUser, Content: "TRADE AGREEMENT: JP-UK CEPA\nFINISHED GOOD TARIFF CODE: 911390\n\nPRODUCT RULE SCHEDULE\n\nCASE FACTS\nAssembly in Vietnam."}}}
	d, err := digest(req)
	if err != nil {
		t.Fatal(err)
	}
	boundary := strings.Index(req.Messages[0].Content, jpprompt.FactsDelimiter) + len(jpprompt.FactsDelimiter)
	for _, kind := range []string{"flag", "scope", "policy", "recipient", "digest", "negative", "out-of-range", "source-delimiter"} {
		t.Run(kind, func(t *testing.T) {
			op := &Operation{rt: &Runtime{policy: confidential.Policy{Recipient: "processor-one"}}}
			proof := japanPromptProof{op: op, scope: op.Scope(), recipient: "processor-one", digest: d, publicEnd: boundary, primaryModel: req.Model}
			var value any = proof
			switch kind {
			case "flag":
				value = true
			case "scope":
				proof.scope.Case = "foreign"
			case "policy":
				proof.scope.Policy.Version++
			case "recipient":
				proof.recipient = "processor-two"
			case "digest":
				proof.digest[0] ^= 1
			case "negative":
				proof.publicEnd = -1
			case "out-of-range":
				proof.publicEnd = len(req.Messages[0].Content) + 1
			case "source-delimiter":
				proof.publicEnd = len(req.Messages[0].Content)
			}
			if kind != "flag" {
				value = proof
			}
			ctx := context.WithValue(context.Background(), japanPromptKey{}, value)
			if _, _, err := boundJapanLiterals(ctx, op, req, d); err == nil {
				t.Fatal("forged/stale proof metadata admitted")
			}
		})
	}
}

func TestJapanPromptLiteralRangesRefuseInvalidOrOverlappingBounds(t *testing.T) {
	for _, spans := range [][]promptSpan{{{-1, 2}}, {{0, 9}}, {{2, 1}}, {{0, 2}, {1, 3}}} {
		if _, _, err := projectLiteralSegments("safe", spans, func(s string) (string, error) { return s, nil }); err == nil {
			t.Fatal("invalid literal ranges accepted")
		}
	}
}
