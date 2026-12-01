package workflow

import (
	"context"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
)

type sealedTypedKey struct{}

// WithSealedTypedText marks texts the server itself stored from typed tables
// (the facts and the source-facts block of a stored source, opened after
// authorization). The compilation registers them for its own scope, so the
// same typed text carried into a new case or request is not refused as pasted
// table text. Pass only text read back from a sealed source, never text a
// client, a file or a model supplied in this request.
func WithSealedTypedText(ctx context.Context, texts ...string) context.Context {
	if len(texts) == 0 {
		return ctx
	}
	prev, _ := ctx.Value(sealedTypedKey{}).([]string)
	return context.WithValue(ctx, sealedTypedKey{}, append(append([]string(nil), prev...), texts...))
}

func registerSealed(ctx context.Context, p *confidential.Projector) {
	texts, _ := ctx.Value(sealedTypedKey{}).([]string)
	for _, t := range texts {
		p.RegisterTypedText(t)
	}
}
