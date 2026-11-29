package enforce

import (
	"context"
	"crypto/sha256"
	"regexp"
	"sort"
	"strings"

	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/confidential"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpcorpus"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/jpprompt"
	"github.com/kendramoss/wassup-hackathon-2026/backend/internal/llm"
)

type japanPromptKey struct{}
type japanPromptProof struct {
	op                          *Operation
	scope                       confidential.Scope
	recipient                   string
	digest                      [32]byte
	publicEnd                   int
	primaryModel, fallbackModel string
}
type promptSpan struct{ start, end int }
type promptLiterals map[int][]promptSpan

var japanHeader = regexp.MustCompile(`^TRADE AGREEMENT: ([^\r\n]+)\nFINISHED GOOD TARIFF CODE: ([0-9]{4,10})\n\nPRODUCT RULE SCHEDULE\n`)

// BindJapanPrompt is called only by the server-owned Japan prompt producer.
// publicEnd is recorded by that builder before appending any customer facts.
// The AST contract restricts producers; this is not a request/header API.
func BindJapanPrompt(ctx context.Context, req llm.Request, publicEnd int, configuredStack ...llm.Model) (context.Context, error) {
	if len(configuredStack) > 1 {
		return nil, errProtocol
	}
	fallbackModel := ""
	if len(configuredStack) == 1 {
		fallbackModel = llm.ConfiguredFallbackModel(configuredStack[0])
	}
	if fallbackModel != "" && !modelShape.MatchString(fallbackModel) {
		return nil, errProtocol
	}
	detached, err := snapshotRequest(req)
	if err != nil {
		return nil, err
	}
	if _, err = japanLiterals(detached, publicEnd); err != nil {
		return nil, err
	}
	op, ok := OperationFrom(ctx)
	if !ok {
		return ctx, nil
	} // the eval-only unguarded baseline needs no privilege
	if _, err = op.validate(ctx, true); err != nil {
		return nil, err
	}
	d, err := digest(detached)
	if err != nil {
		return nil, errProtocol
	}
	proof := japanPromptProof{op: op, scope: op.Scope(), recipient: op.rt.policy.Recipient, digest: d, publicEnd: publicEnd, primaryModel: detached.Model, fallbackModel: fallbackModel}
	return context.WithValue(ctx, japanPromptKey{}, proof), nil
}

func japanLiterals(req llm.Request, publicEnd int) (promptLiterals, error) {
	if (req.System != jpprompt.System && req.System != jpprompt.System+"\n\n"+jpprompt.UnknownStatusRule) || req.SchemaName != "jp_preference" || len(req.Messages) != 1 || req.Messages[0].Role != llm.RoleUser || len(req.Messages[0].Parts) != 0 {
		return nil, errProtocol
	}
	s := req.Messages[0].Content
	header := japanHeader.FindStringSubmatchIndex(s)
	if header == nil {
		return nil, errProtocol
	}
	code := s[header[2]:header[3]]
	if _, ok := jpcorpus.AgreementNames[code]; !ok {
		return nil, errProtocol
	}
	// Both a builder boundary and the exact first delimiter must agree. No
	// marker in the customer suffix can extend the trusted prefix.
	if publicEnd < header[1]+len(jpprompt.FactsDelimiter) || publicEnd > len(s) || strings.Index(s, jpprompt.FactsDelimiter)+len(jpprompt.FactsDelimiter) != publicEnd || !strings.HasSuffix(s[:publicEnd], jpprompt.FactsDelimiter) {
		return nil, errProtocol
	}
	spans := []promptSpan{{0, header[1]}, {publicEnd - len(jpprompt.FactsDelimiter), publicEnd}}
	prefix := s[:publicEnd-len(jpprompt.FactsDelimiter)]
	for _, literal := range []string{jpprompt.Earlier, jpprompt.CustomsAnswer} {
		for offset := header[1]; offset < len(prefix); {
			n := strings.Index(prefix[offset:], literal)
			if n < 0 {
				break
			}
			n += offset
			spans = append(spans, promptSpan{n, n + len(literal)})
			offset = n + len(literal)
		}
	}
	// Only legal citation-line codes, never arbitrary mentions or private
	// fields, have the typed agreement role outside the closed header.
	citation := regexp.MustCompile(`\n\[` + regexp.QuoteMeta(code) + ` (?:Annex|Chapter)[^\r\n\]]{0,400}\]\n`)
	for _, loc := range citation.FindAllStringIndex(prefix, -1) {
		spans = append(spans, promptSpan{loc[0] + 2, loc[0] + 2 + len(code)})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	for i, span := range spans {
		if span.start < 0 || span.end <= span.start || span.end > publicEnd || i > 0 && span.start < spans[i-1].end {
			return nil, errProtocol
		}
	}
	return promptLiterals{-1: {{0, len(req.System)}}, 0: spans}, nil
}

func boundJapanLiterals(ctx context.Context, op *Operation, req llm.Request, d [32]byte) (promptLiterals, [32]byte, error) {
	value := ctx.Value(japanPromptKey{})
	if value == nil {
		return nil, d, nil
	}
	proof, ok := value.(japanPromptProof)
	if !ok || proof.op != op || proof.scope != op.Scope() || proof.recipient != op.rt.policy.Recipient {
		return nil, d, errProtocol
	}
	selectedDigest := d
	if req.Model != proof.primaryModel {
		if proof.fallbackModel == "" || req.Model != proof.fallbackModel {
			return nil, d, errProtocol
		}
		original := req
		original.Model = proof.primaryModel
		var err error
		selectedDigest, err = digest(original)
		if err != nil {
			return nil, d, errProtocol
		}
	}
	if selectedDigest != proof.digest {
		return nil, d, errProtocol
	}
	spans, err := japanLiterals(req, proof.publicEnd)
	if err != nil {
		return nil, d, err
	}
	// Identical unmarked bytes must never hit a literal-preserving preparation.
	key := sha256.Sum256(append([]byte("japan-prompt-literals-v1:"), d[:]...))
	return spans, key, nil
}

func projectLiteralSegments(s string, spans []promptSpan, project textFn) (string, []promptSpan, error) {
	if len(spans) == 0 {
		out, err := project(s)
		return out, nil, err
	}
	var out strings.Builder
	var protected []promptSpan
	offset := 0
	for _, span := range spans {
		if span.start < offset || span.end <= span.start || span.end > len(s) {
			return "", nil, errProtocol
		}
		text, err := project(s[offset:span.start])
		if err != nil {
			return "", nil, err
		}
		out.WriteString(text)
		start := out.Len()
		out.WriteString(s[span.start:span.end])
		protected = append(protected, promptSpan{start, out.Len()})
		offset = span.end
	}
	tail, err := project(s[offset:])
	if err != nil {
		return "", nil, err
	}
	out.WriteString(tail)
	return out.String(), protected, nil
}
