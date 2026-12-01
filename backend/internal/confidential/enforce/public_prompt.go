package enforce

import (
	"context"
	"crypto/sha256"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

type publicPromptKey struct{}
type publicPromptProof struct {
	op        *Operation
	scope     confidential.Scope
	recipient string
	digest    [32]byte
	spans     []promptSpan
}

// BindPublicText marks byte ranges of a one-message prompt as public text the
// server wrote from its own data (#1161: AD/CVD order names and scopes), so
// the guard sends them as written. Everything outside the ranges is still
// minimized. Only the AD/CVD scope reader produces this proof (AST contract);
// it is bound to the exact request.
func BindPublicText(ctx context.Context, req llm.Request, public [][2]int) (context.Context, error) {
	detached, err := snapshotRequest(req)
	if err != nil {
		return nil, err
	}
	spans, err := publicSpans(detached, public)
	if err != nil {
		return nil, err
	}
	op, ok := OperationFrom(ctx)
	if !ok {
		return ctx, nil
	}
	if _, err = op.validate(ctx, true); err != nil {
		return nil, err
	}
	d, err := publicDigest(detached)
	if err != nil {
		return nil, errProtocol
	}
	return context.WithValue(ctx, publicPromptKey{}, publicPromptProof{op: op, scope: op.Scope(), recipient: op.rt.policy.Recipient, digest: d, spans: spans}), nil
}

func publicSpans(req llm.Request, public [][2]int) ([]promptSpan, error) {
	if len(req.Messages) != 1 || req.Messages[0].Role != llm.RoleUser || len(req.Messages[0].Parts) != 0 || len(req.Tools) != 0 || len(public) == 0 {
		return nil, errProtocol
	}
	n := len(req.Messages[0].Content)
	spans := make([]promptSpan, 0, len(public))
	for i, p := range public {
		if p[0] < 0 || p[1] <= p[0] || p[1] > n || i > 0 && p[0] < public[i-1][1] {
			return nil, errProtocol
		}
		spans = append(spans, promptSpan{p[0], p[1]})
	}
	return spans, nil
}

// publicDigest ignores the model name so a configured fallback model sends
// the same bound prompt.
func publicDigest(req llm.Request) ([32]byte, error) {
	req.Model = ""
	return digest(req)
}

func boundPublicLiterals(ctx context.Context, op *Operation, req llm.Request, d [32]byte) (promptLiterals, [32]byte, error) {
	value := ctx.Value(publicPromptKey{})
	if value == nil {
		return nil, d, nil
	}
	proof, ok := value.(publicPromptProof)
	if !ok || proof.op != op || proof.scope != op.Scope() || proof.recipient != op.rt.policy.Recipient {
		return nil, d, errProtocol
	}
	got, err := publicDigest(req)
	if err != nil || got != proof.digest {
		return nil, d, errProtocol
	}
	// Identical unmarked bytes must never hit a literal-preserving preparation.
	key := sha256.Sum256(append([]byte("public-prompt-literals-v1:"), d[:]...))
	return promptLiterals{-1: {{0, len(req.System)}}, 0: proof.spans}, key, nil
}
